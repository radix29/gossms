package tui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/filesystem"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azdatalake/service"
	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

// detail_browser_azure_storage.go lists an External Data Source whose Location
// is in Azure Storage (ADLS Gen2, OneLake) — the folder Fabric's OPENROWSET
// and BULK INSERT read relative paths from. gossms lists it itself, from the
// client, through the storage's DFS endpoint: as the connection's Entra user
// (the identity Fabric reads as), anonymously without one.

// storageColumns are an Azure Storage folder listing's columns.
var storageColumns = append(slices.Clone(extColumns), "Owner", "Group", "Permissions")

// storageRoot is s's Location as the https DFS URL of a folder,
// https://host[/filesystem[/path]] — the account itself without a file
// system — when it is one in Azure Storage and s has no
// credential: abfss://fs@host/p (abfs, adls, abs, wasbs, wasb alike, and
// SQL Server 2022's adls://host/fs/p), or https://host/fs/p on a dfs or blob
// endpoint — blob mapped to dfs, which lists a hierarchical namespace. HADOOP
// sources, out of scope, are not.
func storageRoot(s *gosmo.ExternalDataSource) (string, bool) {
	if s.Credential != "" || strings.EqualFold(s.Type, "HADOOP") {
		return "", false
	}
	scheme, rest, ok := strings.Cut(s.Location, "://")
	if !ok {
		return "", false
	}
	// A query (a SAS) or fragment names no folder.
	rest, _, _ = strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	authority, path, _ := strings.Cut(rest, "/")
	var fs, host string
	switch strings.ToLower(scheme) {
	case "abfss", "abfs", "adls", "abs", "wasbs", "wasb":
		if f, h, ok := strings.Cut(authority, "@"); ok {
			fs, host = f, h
			break
		}
		fallthrough
	case "https":
		host = authority
		fs, path, _ = strings.Cut(path, "/")
	default:
		return "", false
	}
	// Fabric reads the Location's path literally (a %20 is not a space), and so
	// does the listing, which escapes its Prefix itself.
	host = strings.Replace(strings.ToLower(host), ".blob.", ".dfs.", 1)
	if !isAzureDFSHost(host) {
		return "", false
	}
	// No file system: the account, whose Details list its file systems.
	root := "https://" + host
	if fs != "" {
		root += "/" + fs
	}
	if path = strings.Trim(path, "/"); fs != "" && path != "" {
		root += "/" + path
	}
	return root, true
}

// azureDFSSuffixes end the names of Azure's own DFS endpoints: each cloud's
// accounts, those in a DNS zone (acct.z01.dfs.storage.azure.net), and OneLake.
var azureDFSSuffixes = []string{
	".dfs.core.windows.net",
	".dfs.core.usgovcloudapi.net",
	".dfs.core.chinacloudapi.cn",
	".dfs.storage.azure.net",
	".dfs.fabric.microsoft.com",
}

// isAzureDFSHost reports whether host, lower case and maybe with a port, is
// one of Azure's. The Location is whatever the database's owner wrote and the
// listing sends the user's token there: a ".dfs." anywhere in the name gave it
// to acct.dfs.example.com, whose 401 could also name the resource of the next
// token the SDK asks for. Only a name and a numeric port pass: in
// acct.dfs.core.windows.net:443@example.com the host is example.com.
func isAzureDFSHost(host string) bool {
	host, port, _ := strings.Cut(host, ":")
	if strings.Trim(port, "0123456789") != "" || strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" {
		return false
	}
	return slices.ContainsFunc(azureDFSSuffixes, func(s string) bool { return strings.HasSuffix(host, s) })
}

// isStorageURL reports whether a listing root is storageRoot's, not a folder
// on the SQL Server host.
func isStorageURL(root string) bool { return strings.HasPrefix(root, "https://") }

// storagePaths are a storage listing's path rules: '/'-separated URLs.
type storagePaths struct{}

func (storagePaths) Join(dir, name string) string { return strings.TrimSuffix(dir, "/") + "/" + name }

func (storagePaths) Parent(dir string) string { return dir[:strings.LastIndex(dir, "/")] }

// storageListing lists the folder dir, an https URL under storageRoot, folders
// first.
func storageListing(ctx context.Context, sc *dbconn.ServerConn, dir string) ([][]string, error) {
	host, path, _ := strings.Cut(strings.TrimPrefix(dir, "https://"), "/")
	fs, prefix, _ := strings.Cut(path, "/")
	cred, err := sc.StorageCredential(ctx)
	if err != nil {
		return nil, err
	}
	if fs == "" {
		return listFileSystems(ctx, "https://"+host+"/", cred)
	}
	fsURL := "https://" + host + "/" + url.PathEscape(fs)
	opts := &filesystem.ListPathsOptions{}
	if prefix != "" {
		opts.Prefix = &prefix
	}
	rows, err := listStorageAs(ctx, fsURL, cred, opts)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b []string) int {
		if (a[1] == detailFolderValue) != (b[1] == detailFolderValue) {
			if a[1] == detailFolderValue {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a[0]), strings.ToLower(b[0]))
	})
	return rows, nil
}

// listFileSystems lists an account's file systems as folders, by name, as
// cred's identity or, nil, anonymously (which an account normally refuses).
func listFileSystems(ctx context.Context, serviceURL string, cred azcore.TokenCredential) ([][]string, error) {
	var c *service.Client
	var err error
	if cred != nil {
		c, err = service.NewClient(serviceURL, cred, storageServiceOptions)
	} else {
		c, err = service.NewClientWithNoCredential(serviceURL, storageServiceOptions)
	}
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for pager := c.NewListFileSystemsPager(nil); pager.More(); {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range page.FileSystemItems {
			var modified string
			if f.Properties != nil && f.Properties.LastModified != nil {
				modified = formatSQLDate(f.Properties.LastModified.Local())
			}
			rows = append(rows, []string{deref(f.Name), detailFolderValue, "", modified, "", "", ""})
		}
	}
	slices.SortFunc(rows, func(a, b []string) int { return strings.Compare(strings.ToLower(a[0]), strings.ToLower(b[0])) })
	return rows, nil
}

// storageServiceOptions are listFileSystems' client options; tests point them
// at a local server.
var storageServiceOptions *service.ClientOptions

// listStorageAs lists as cred's identity — or as anyone may when the storage
// refuses it (401/403: a public container refuses a user with no role on its
// account, another tenant's, that it serves anonymously) or when its token needs
// a sign-in Credential never starts: AuthenticationRequiredError, or
// ErrUnsupported to a claims challenge (Conditional Access).
func listStorageAs(ctx context.Context, fsURL string, cred azcore.TokenCredential, opts *filesystem.ListPathsOptions) ([][]string, error) {
	rows, err := listStoragePaths(ctx, fsURL, cred, opts)
	_, signIn := errors.AsType[*azidentity.AuthenticationRequiredError](err)
	signIn = signIn || errors.Is(err, gosmo.ErrUnsupported)
	if re, ok := errors.AsType[*azcore.ResponseError](err); signIn || ok && cred != nil &&
		(re.StatusCode == http.StatusUnauthorized || re.StatusCode == http.StatusForbidden) {
		if anon, aerr := listStoragePaths(ctx, fsURL, nil, opts); aerr == nil {
			return anon, nil
		}
	}
	return rows, err
}

// storageClientOptions are the storage clients' options; tests point them at
// a local server.
var storageClientOptions *filesystem.ClientOptions

// listStoragePaths lists one folder of the file system at fsURL, as cred's
// identity or, nil, anonymously.
func listStoragePaths(ctx context.Context, fsURL string, cred azcore.TokenCredential, opts *filesystem.ListPathsOptions) ([][]string, error) {
	var c *filesystem.Client
	var err error
	if cred != nil {
		c, err = filesystem.NewClient(fsURL, cred, storageClientOptions)
	} else {
		c, err = filesystem.NewClientWithNoCredential(fsURL, storageClientOptions)
	}
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for pager := c.NewListPathsPager(false, opts); pager.More(); {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range page.Paths {
			name := deref(p.Name)
			name = name[strings.LastIndex(name, "/")+1:]
			kind, size := "File", ""
			if p.ContentLength != nil {
				size = core.FormatBytes(*p.ContentLength)
			}
			if p.IsDirectory != nil && *p.IsDirectory {
				kind, size = detailFolderValue, ""
			}
			var modified string
			if t, err := time.Parse(time.RFC1123, deref(p.LastModified)); err == nil {
				modified = formatSQLDate(t.Local())
			}
			rows = append(rows, []string{name, kind, size, modified, deref(p.Owner), deref(p.Group), deref(p.Permissions)})
		}
	}
	return rows, nil
}

// storageError is why a storage listing failed, in one line: the service's
// status and error code ("Forbidden AuthorizationPermissionMismatch"), or the
// first line of anything else (a DNS or firewall failure, a sign-in error).
func storageError(err error) string {
	if re, ok := errors.AsType[*azcore.ResponseError](err); ok {
		return strings.TrimSpace(http.StatusText(re.StatusCode) + " " + re.ErrorCode)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	line, _, _ := strings.Cut(err.Error(), "\n")
	return line
}

// fabricOpenrowsetQuery reads the file bulk — relative to data source ds's
// Location, or with no ds a path OPENROWSET resolves itself (a OneLake Files
// node's, oneLakeBulkPath) — on Fabric DW, which infers the format from the
// extension; free text (.txt, .xml, .fmt, …) is read line by line as CSV and
// .json as JSONL, which Fabric does not infer (Msg 15853 for .json). Nothing
// elsewhere: no other platform here has a verified form for storage. A name
// holding '*' gets none: Fabric reads it as a wildcard, so the query would read
// other files too.
func fabricOpenrowsetQuery(sc *dbconn.ServerConn, bulk, ds string) (string, bool) {
	if strings.Contains(bulk, "*") {
		return "", false
	}
	ext := ""
	if i := strings.LastIndex(bulk, "."); i >= 0 {
		ext = strings.ToLower(bulk[i:])
	}
	format, extra := "", ""
	switch ext {
	case ".parquet", ".tsv", ".jsonl", ".ndjson", ".ldjson":
	case ".csv":
		// Spelled out for the user to flip on seeing a header in row 1.
		format, extra = "CSV", "HEADER_ROW = FALSE"
	case ".txt", ".xml", ".fmt", ".log", ".sql", ".ini", ".md":
		// Free text, one row per line: a NUL field terminator never splits a
		// line, and no field quote lets a '"' in it through (Msg 19733). The
		// encoding is spelled out (UTF-8, the common case) for the user to
		// change: 'widechar' reads UTF-16. A bcp format file gets a tab
		// terminator instead, to change to ' ' for a space-aligned one.
		format = "CSV"
		term := "0x00"
		if ext == ".fmt" {
			term = "\\t"
		}
		extra = strings.Join([]string{"DATAFILETYPE = 'char'", "CODEPAGE = '65001'", "ROWTERMINATOR = '\\n'",
			"FIELDTERMINATOR = '" + term + "'", "FIELDQUOTE = ''"}, ",\n"+openrowsetIndent)
	case ".json":
		format = "JSONL"
	default:
		return "", false
	}
	if !sc.IsFabricDW() {
		return "", false
	}
	var opts []string
	if ds != "" {
		opts = append(opts, "DATA_SOURCE = "+gosmo.QuoteLiteral(ds))
	}
	if format != "" {
		opts = append(opts, "FORMAT = '"+format+"'")
	}
	if extra != "" {
		opts = append(opts, extra)
	}
	text := "SELECT TOP 10 *\nFROM OPENROWSET(BULK " + gosmo.QuoteLiteral(bulk)
	if len(opts) > 0 {
		text += ",\n" + openrowsetIndent + strings.Join(opts, ",\n"+openrowsetIndent)
	}
	return text + ") AS r;\n", true
}

// openrowsetIndent aligns OPENROWSET's options under BULK.
const openrowsetIndent = "                "

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
