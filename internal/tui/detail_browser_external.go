package tui

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// detail_browser_external.go is the Detail Browser's view of the External
// Resources families — external data sources, file formats and libraries.
// Its own file for the reason explorer_external.go is: these three are
// PolyBase and Machine Learning Services objects, a sibling of Views rather
// than anything under Programmability.
//
// Like every other detail view here, each leaf reuses the finder its
// Properties page uses.

// externalFolderDetail lists one of the three External Resources folders.
func externalFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	n := node.data
	d, err := sc.Server.DatabaseByName(ctx, n.DBName)
	if err != nil {
		return nil, nil, err
	}

	switch n.Type {
	case NodeExternalDataSources:
		srcs, err := d.ExternalDataSources(ctx)
		if err != nil {
			return nil, nil, err
		}
		srcs = slices.DeleteFunc(slices.Clone(srcs), func(s *gosmo.ExternalDataSource) bool { return hiddenDataSource(sc, s.Name) })
		rows := folderRows(n.Filter, srcs, objs, func(s *gosmo.ExternalDataSource) ([]string, nodeData) {
			_, local := listingRoot(sc, s)
			return []string{s.Name, s.Type, s.Location, s.Credential, s.DatabaseName}, nodeData{Type: NodeExternalDataSource, DBName: n.DBName, Name: s.Name, LocalFolder: local}
		})
		if sc.IsFabricDW() && !oneLakeFilesHidden(sc) {
			obj := nodeData{Type: NodeOneLakeFiles, DBName: n.DBName, Name: oneLakeFilesLabel, LocalFolder: true}
			if n.Filter.matches(obj) {
				rows = append([][]string{{oneLakeFilesLabel, "OneLake", "", "", ""}}, rows...)
				*objs = append([]nodeData{obj}, *objs...)
			}
		}
		return []string{"Name", "Type", "Location", "Credential", "Database"}, rows, nil

	case NodeExternalFileFormats:
		fmts, err := d.ExternalFileFormats(ctx)
		if err != nil {
			return nil, nil, err
		}
		rows := folderRows(n.Filter, fmts, objs, func(f *gosmo.ExternalFileFormat) ([]string, nodeData) {
			return []string{f.Name, f.FormatType, f.FieldTerminator, f.Encoding, f.DataCompression}, nodeData{Type: NodeExternalFileFormat, DBName: n.DBName, Name: f.Name}
		})
		return []string{"Name", "Format", "Field Terminator", "Encoding", "Compression"}, rows, nil

	default: // NodeExternalLibraries
		libs, err := d.ExternalLibraries(ctx)
		if err != nil {
			return nil, nil, err
		}
		rows := folderRows(n.Filter, libs, objs, func(l *gosmo.ExternalLibrary) ([]string, nodeData) {
			return []string{l.Name, l.Language, l.Scope, l.Owner}, nodeData{Type: NodeExternalLibrary, DBName: n.DBName, Name: l.Name}
		})
		return []string{"Name", "Language", "Scope", "Owner"}, rows, nil
	}
}

// externalDetail is the Property/Value view of one external resource leaf.
func externalDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	n := node.data
	switch n.Type {
	case NodeExternalDataSource:
		s, err := findExternalDataSource(ctx, sc, n.DBName, n.Name)
		if err != nil {
			return nil, nil, err
		}
		// ConnectionOptions and PushdownEnabled are 2019+; gosmo reads them
		// as empty and false on an older instance rather than failing, so
		// they are shown unconditionally and read as "not set" there.
		return propertyRows(
			"Name", s.Name,
			"Type", s.Type,
			"Location", s.Location,
			"Credential", s.Credential,
			"Resource manager", s.ResourceManagerLocation,
			"Database", s.DatabaseName,
			"Shard map", s.ShardMapName,
			"Connection options", s.ConnectionOptions,
			"Pushdown enabled", boolStr(s.PushdownEnabled),
		)

	case NodeExternalFileFormat:
		f, err := findExternalFileFormat(ctx, sc, n.DBName, n.Name)
		if err != nil {
			return nil, nil, err
		}
		rows := [][]string{
			{"Name", f.Name},
			{"Format type", f.FormatType},
			{"Field terminator", f.FieldTerminator},
			{"String delimiter", f.StringDelimiter},
			{"Row terminator", f.RowTerminator},
			{"Date format", f.DateFormat},
			{"Use type default", boolStr(f.UseTypeDefault)},
			{"Encoding", f.Encoding},
			{"Data compression", f.DataCompression},
			{"SerDe method", f.SerDeMethod},
		}
		// FirstRow and ParserVersion are 2019+ and read as zero/empty below
		// it — shown only when the instance actually has them, since a
		// "First row 0" line on a 2017 instance describes the read, not the
		// format.
		if f.FirstRow > 0 {
			rows = append(rows, []string{"First row", strconv.Itoa(f.FirstRow)})
		}
		if f.ParserVersion != "" {
			rows = append(rows, []string{"Parser version", f.ParserVersion})
		}
		return propertyValueColumns, rows, nil

	default: // NodeExternalLibrary
		l, err := findExternalLibrary(ctx, sc, n.DBName, n.Name)
		if err != nil {
			return nil, nil, err
		}
		return propertyRows(
			"Name", l.Name,
			"Language", l.Language,
			"Scope", l.Scope,
			"Owner", l.Owner,
		)
	}
}

// extColumns are an External Data Source folder listing's columns.
var extColumns = []string{"Name", "Type", "Size", "Last Modified"}

// externalDataSourceListing lists the folder dir ("" for the Location) of an
// External Data Source whose Location listingRoot accepts, or of a OneLake
// Files node. ok is false for any other node or data source, which keep their
// Property/Value view.
//
// A folder on the SQL Server host is listed by the server, through the
// connection: the disk BULK INSERT reads, not the one gossms runs on (see
// serverFS). One in Azure Storage is listed from the client (storageListing).
// A subfolder that no longer exists lists the Location; any other failure shows
// the data source's properties under a status line instead.
func externalDataSourceListing(ctx context.Context, sc *dbconn.ServerConn, snap *explorerNode, dir string) (*detailResult, bool) {
	var root string
	switch snap.data.Type {
	case NodeOneLakeFiles:
		var err error
		if root, err = oneLakeFilesRoot(ctx, sc, snap.data.DBName); err != nil {
			status := err.Error() // errNoWorkspace reads "N/A: …"
			if !errors.Is(err, errNoWorkspace) {
				status = "Files are not accessible: " + status
			}
			return &detailResult{cols: propertyValueColumns, rows: [][]string{{"Status", status}}, uncacheable: true}, true
		}
		snap = snap.snapshot() // cannotList's Location is the root listed
		snap.data.StorageRoot = root
	case NodeExternalDataSource:
		s, err := findExternalDataSource(ctx, sc, snap.data.DBName, snap.data.Name)
		if err != nil {
			// Not the fallback: its own read could succeed and cache Property/Value
			// for a source that lists.
			return &detailResult{err: err, uncacheable: true}, true
		}
		var ok bool
		if root, ok = listingRoot(sc, s); !ok {
			return nil, false
		}
	default:
		return nil, false
	}
	// A folder the Location no longer holds (an ALTER moved it) lists the Location.
	if !underRoot(dir, root) {
		dir = ""
	}
	path := cmp.Or(dir, root)
	if isStorageURL(root) {
		// Half the budget: a storage that never answers (a firewall dropping
		// packets) still leaves cannotList time to read the properties.
		sctx, cancel := context.WithTimeout(ctx, childFetchTimeout/2)
		defer cancel()
		rows, err := storageListing(sctx, sc, path)
		if re, ok := errors.AsType[*azcore.ResponseError](err); ok && dir != "" && re.StatusCode == http.StatusNotFound {
			// The folder went away: list the Location, not its properties.
			return externalDataSourceListing(ctx, sc, snap, "")
		} else if ok && re.StatusCode == http.StatusNotFound && snap.data.Type == NodeOneLakeFiles {
			// A renamed workspace or item: look it up again, and list the new
			// folder if there is one.
			forgetOneLakeRoot(sc, snap.data.DBName, root)
			if now, _ := oneLakeFilesRoot(ctx, sc, snap.data.DBName); now != "" && now != root {
				return externalDataSourceListing(ctx, sc, snap, "")
			}
		}
		if err != nil {
			return cannotList(ctx, sc, snap, "The content cannot be listed: "+storageError(err)), true
		}
		return &detailResult{cols: storageColumns, rows: rows, extRoot: root, extDir: dir, uncacheable: true}, true
	}
	found, err := sc.Server.EnumFileSystem(ctx, path)
	if err == nil {
		err = legacyListingRefusal(sc, found)
	}
	// The DMF lists a missing path, or a file, as an empty folder.
	missing := false
	if err == nil && len(found) == 0 {
		exists, isDir, xerr := sc.Server.FileSystemExists(ctx, path)
		missing = xerr == nil && !(exists && isDir)
	}
	if missing && dir != "" {
		// The folder went away: list the Location, not its properties.
		return externalDataSourceListing(ctx, sc, snap, "")
	}
	if err != nil || missing {
		return cannotList(ctx, sc, snap, "The content cannot be listed"), true
	}
	sizeUnknown := sc.Server.EnumFileSystemIsLegacy()
	slices.SortFunc(found, func(a, b *gosmo.FileSystemEntry) int {
		if a.IsDirectory != b.IsDirectory {
			if a.IsDirectory {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var rows [][]string
	for _, e := range found {
		if e.Name == "." || e.Name == ".." {
			continue
		}
		kind, size := "File", core.FormatBytes(e.Size)
		if e.IsDirectory {
			kind, size = detailFolderValue, ""
		}
		if sizeUnknown {
			size = ""
		}
		rows = append(rows, []string{e.Name, kind, size, formatSQLDate(e.LastModified)})
	}
	// Uncacheable: the cache is per node, not per folder.
	return &detailResult{cols: extColumns, rows: rows, extRoot: root, extDir: dir, uncacheable: true}, true
}

// underRoot reports whether dir is root or a folder under it (\ or / paths).
func underRoot(dir, root string) bool {
	rest, ok := strings.CutPrefix(dir, root)
	return dir == "" || ok && (rest == "" || strings.ContainsAny(rest[:1], `/\`) || strings.ContainsAny(root[len(root)-1:], `/\`))
}

// cannotList is a data source's properties under a status line, for a
// Location that does not list; a OneLake Files node has only its folder.
func cannotList(ctx context.Context, sc *dbconn.ServerConn, snap *explorerNode, status string) *detailResult {
	if snap.data.Type == NodeOneLakeFiles {
		return &detailResult{cols: propertyValueColumns, rows: [][]string{{"Status", status}, {"Location", snap.data.StorageRoot}}, uncacheable: true}
	}
	var objs []nodeData
	cols, rows, err := fetchNodeDetails(ctx, sc, snap, &objs)
	if err == nil {
		rows = append([][]string{{"Status", status}}, rows...)
	}
	return &detailResult{cols: cols, rows: rows, err: err, uncacheable: true}
}

// listingRoot is the folder s's Details list: in Azure Storage (storageRoot)
// or on the SQL Server host (serverLocalRoot).
func listingRoot(sc *dbconn.ServerConn, s *gosmo.ExternalDataSource) (string, bool) {
	if root, ok := storageRoot(s); ok {
		return root, true
	}
	return serverLocalRoot(sc, s)
}

// extPaths are the path rules of the folder listing shown.
func (db *DetailBrowser) extPaths() (interface {
	Join(dir, name string) string
	Parent(dir string) string
}, bool) {
	if isStorageURL(db.extRoot) {
		return storagePaths{}, true
	}
	return newServerFS(resolveConn(db.currentNode))
}

// serverLocalRoot is s's Location cleaned by the server's path rules, when it
// is a folder on a Windows (drive letter) or Linux (/...) SQL Server host and s
// has no credential.
func serverLocalRoot(sc *dbconn.ServerConn, s *gosmo.ExternalDataSource) (string, bool) {
	fs, ok := newServerFS(sc)
	// Fabric DW has no host disk to read, and no SINGLE_CLOB/SINGLE_BLOB.
	if !ok || s.Credential != "" || sc.IsFabricDW() {
		return "", false
	}
	loc := s.Location
	switch sc.Server.Info().Platform {
	case "Windows":
		ok = len(loc) >= 3 && loc[1] == ':' && (loc[2] == '\\' || loc[2] == '/') &&
			('A' <= loc[0] && loc[0] <= 'Z' || 'a' <= loc[0] && loc[0] <= 'z')
	case "Linux":
		ok = strings.HasPrefix(loc, "/")
	default:
		ok = false
	}
	if !ok {
		return "", false
	}
	return fs.Clean(loc), true
}

// enterExtFolder lists the folder row row names, when the pane shows a folder
// listing, and reports whether it did.
func (db *DetailBrowser) enterExtFolder(a *App, row int) bool {
	if db.extRoot == "" || row < 0 || row >= len(db.base.rows) {
		return false
	}
	cells := db.grid.Row(row)
	if len(cells) < 2 || cells[1] != detailFolderValue {
		return false
	}
	fs, ok := db.extPaths()
	if !ok {
		return false
	}
	db.extDir = fs.Join(cmp.Or(db.extDir, db.extRoot), cells[0])
	db.ShowNodeDetails(a, db.currentNode)
	return true
}

// extUp lists the folder above the one shown, never above the Location: at
// the Location, or while a folder loads (extRoot unknown), it does nothing.
func (db *DetailBrowser) extUp(a *App) {
	fs, ok := db.extPaths()
	if !ok || db.extRoot == "" || db.extDir == "" {
		return
	}
	db.extDir = fs.Parent(db.extDir)
	if len(db.extDir) <= len(db.extRoot) {
		db.extDir = ""
	}
	db.ShowNodeDetails(a, db.currentNode)
}

// extQueryItems is a folder listing's cell-menu entry: Query on a file opens
// a query panel reading it with OPENROWSET(BULK): a host file by its absolute
// path (openrowsetQuery; DATA_SOURCE takes no local Location), a storage file
// relative to the Location with DATA_SOURCE on Fabric DW only
// (fabricOpenrowsetQuery), and nothing for a storage file elsewhere or with an
// unknown extension.
func (a *App) extQueryItems(db *DetailBrowser) []controls.MenuItem {
	// The selection, not the cursor: a Ctrl+click that unmarks a row leaves the
	// cursor on it.
	rows := db.grid.SelectedRows()
	if len(rows) != 1 {
		return nil
	}
	cells := db.grid.Row(rows[0])
	node := db.currentNode
	sc := resolveConn(node)
	fs, ok := db.extPaths()
	if len(cells) < 2 || cells[1] != "File" || !ok {
		return nil
	}
	path := fs.Join(cmp.Or(db.extDir, db.extRoot), cells[0])
	text := openrowsetQuery(path, cells[0])
	if isStorageURL(db.extRoot) {
		rel := strings.TrimPrefix(path, db.extRoot+"/")
		bulk, ds := rel, node.data.Name
		if node.data.Type == NodeOneLakeFiles {
			bulk, ds = oneLakeBulkPath(rel), ""
		}
		if text, ok = fabricOpenrowsetQuery(sc, bulk, ds); !ok {
			return nil
		}
	}
	return []controls.MenuItem{{Label: "Query", Action: func() {
		a.openQueryWithText(sc, node.data.DBName, text)
	}}}
}

// openrowsetQuery reads the file name at path whole: SINGLE_CLOB for a text
// extension, SINGLE_BLOB for anything else. Those are the only forms SQL Server
// 2017–2025 reads a local file in without a format file: FORMAT = 'CSV' wants
// one (Msg 472), and FIELDTERMINATOR, WITH and FORMAT = 'PARQUET' are refused
// for a local path (Msgs 102 on 2022, 5369/5374/5371 on 2025).
func openrowsetQuery(path, name string) string {
	opts := "SINGLE_BLOB"
	ext := ""
	if i := strings.LastIndex(name, "."); i >= 0 {
		ext = strings.ToLower(name[i:])
	}
	switch ext {
	case ".csv", ".tsv", ".txt", ".json", ".jsonl", ".ndjson", ".xml", ".log", ".sql", ".ini", ".md":
		opts = "SINGLE_CLOB"
	}
	return "SELECT TOP 10 *\nFROM OPENROWSET(BULK " + gosmo.QuoteLiteral(path) + ",\n" + openrowsetIndent + opts + ") AS r;\n"
}
