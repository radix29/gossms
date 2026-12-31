package sqlpackage

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gossms/internal/cli/output"
)

func files(m map[string]string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		s, ok := m[name]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return []byte(s), nil
	}
}

func (r *Request) summary() string {
	var out []string
	for _, n := range r.seen {
		out = append(out, n+"="+r.values[n])
	}
	set := func(s Setting) string { return s.Name + "=" + s.Value }
	out = append(out, slicex.Map(r.Properties, func(s Setting) string { return "p:" + set(s) })...)
	out = append(out, slicex.Map(r.Variables, func(s Setting) string { return "v:" + set(s) })...)
	return r.Action.String() + " " + strings.Join(out, " ")
}

// TestRead has the command lines that Microsoft's tool was seen to accept, and ours.
func TestRead(t *testing.T) {
	env := Env{ReadFile: files(map[string]string{
		"all":    "\ufeff/a:Script  # to the end\n  # a \"comment\n\n/sf:n#o.dacpac\n/tdn:\"a b\"c \"/op:o x.sql\"",
		"win":    "/sf:C:\\x\\y.dacpac\r\n/a:Inspect\r\n",
		"outer":  "/a:Inspect @win2",
		"win2":   "/sf:x",
		"quoted": `/a:Inspect /sf:"a""b"`,
	})}
	for _, tc := range []struct{ line, want string }{
		{"/Action:Inspect|/SourceFile:a.dacpac", "Inspect SourceFile=a.dacpac"},
		{"-a:inspect|-SF:a:b", "Inspect SourceFile=a:b"},
		{"--ACTION:Inspect||--sf:/x/y", "Inspect SourceFile=/x/y"},
		{"/a:Inspect|/sf:x|/q", "Inspect SourceFile=x Quiet=True"},
		{"/a:Inspect|/sf:x|/q:false|/d:TRUE", "Inspect SourceFile=x Quiet=False Diagnostics=True"},
		{"/a:Inspect|/sf:x|/q+|/d-", "Inspect SourceFile=x Quiet=True Diagnostics=False"},
		{"/a:Export|/ssn:s|/sdn:d|/tf:f|/p:tabledata=a.b|/p:TableData=c.d|/p:verifyextraction=false",
			"Export SourceServerName=s SourceDatabaseName=d TargetFile=f p:TableData=a.b p:TableData=c.d p:VerifyExtraction=False"},
		{"/a:Script|/sf:x|/tf:y|/tdn:d|/op:o|/v:A=1|/v:B=x=y", "Script SourceFile=x TargetFile=y TargetDatabaseName=d OutputPath=o v:A=1 v:B=x=y"},
		{"/a:Import|/tec:true|/tt:30|/mp:4|/ua:False", "Import TargetEncryptConnection=True TargetTimeout=30 MaxParallelism=4 UniversalAuthentication=False"},
		// At its default, what is not supported does no harm.
		{"/a:Extract|/p:ExtractTarget=dacpac|/p:ExtractApplicationScopedObjectsOnly=True", "Extract p:ExtractTarget=DacPac p:ExtractApplicationScopedObjectsOnly=True"},
		{"@all", "Script SourceFile=n#o.dacpac TargetDatabaseName=a bc OutputPath=o x.sql"},
		{"/@win", `Inspect SourceFile=C:\x\y.dacpac`},
		{"@outer|/q", "Inspect SourceFile=x Quiet=True"},
		{"@quoted", "Inspect SourceFile=ab"},
	} {
		r, err := Read(strings.Split(tc.line, "|"), env)
		if err != nil {
			t.Errorf("%s: %v", tc.line, err)
		} else if got := strings.TrimSpace(r.summary()); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.line, got, tc.want)
		}
	}
}

func TestReadErrors(t *testing.T) {
	env := Env{ReadFile: files(map[string]string{"loop": "@loop2", "loop2": "@loop", "open": `/a:Inspect /sf:"x`, "bad": "\xff\xfe\x00"})}
	for _, tc := range []struct{ line, message, hint string }{
		{"/sf:x", "no /Action: given", ""},
		{"/a:Inspekt", "/Action:Inspekt is not a valid value", "one of Extract"},
		{"/a:Inspect", "the Inspect action needs /SourceFile:", ""},
		{"/a:Inspect|/sf", "/SourceFile needs a value", ""},
		{"/a:Inspect|/sf:", "/SourceFile needs a value", ""},
		{"/a:Inspect|/sf:x|/sf:y", "/SourceFile is given twice", ""},
		{"/a:Inspect|/A:Inspect", "/Action is given twice", ""},
		{"/a:Inspect|/sf:x|/q:yes", "/Quiet:yes is not a valid value", "True or False"},
		{"/a:Export|/mp:x", "/MaxParallelism:x is not a valid value", "whole number"},
		{"/a:Inspect|/sf:x|/tf:y", "the Inspect action does not take /TargetFile", "/Action:Inspect /?"},
		{"/a:Inspect|/sf:x|/p:A=1", "the Inspect action does not take /Properties", ""},
		{"/a:Export|/v:A=1", "the Export action does not take /Variables", ""},
		{"/a:Inspect|/SorceFile:x", "unknown parameter /SorceFile", "/SourceFile?"},
		{"/Action=Inspect", "unknown parameter /Action", "with a colon"},
		{"/a:Inspect|/sf:x|-o|json", "unknown parameter /o", "/OutputFormat:json"},
		{"/", "a parameter without a name", ""},
		{"/a:Inspect|/sf:a|b.dacpac", "the text after /SourceFile is not a parameter", "in quotes"},
		{"Inspect", "the text in place 1 is not a parameter", ""},
		{"/a:Publish|/p:IgnoreWhitespac=True", "the Publish action has no property IgnoreWhitespac", "/p:IgnoreWhitespace="},
		{"/a:Export|/p:IgnoreWhitespace=True", "the Export action has no property", ""},
		{"/a:Publish|/p:IgnoreWhitespace=1", "/p:IgnoreWhitespace=1 is not a valid value", "True or False"},
		{"/a:Publish|/p:IgnoreWhitespace=True|/p:ignorewhitespace=True", "/p:IgnoreWhitespace is given twice", ""},
		{"/a:Publish|/p:IgnoreWhitespace", "/Properties:IgnoreWhitespace needs a name and a value", ""},
		{"/a:Extract|/p:ExtractTarget=Flat", "/p:ExtractTarget=Flat is not supported yet", "/p:ExtractTarget=DacPac"},
		{"/a:Extract|/p:AzureStorageKey=hunter2", "/p:AzureStorageKey is not supported", ""},
		{"/a:Export|/ua", "/UniversalAuthentication is not supported yet", ""},
		{"/a:Import|/dpf:x", "/DiagnosticsPackageFile is not supported", ""},
		{"/a:Script|/sf:x|/ssn:y", "/SourceFile and /SourceServerName are both given", ""},
		{"/a:Script|/scs:x|/sdn:y", "/SourceConnectionString and /SourceDatabaseName are both given", ""},
		{"/a:Script|/tf:x|/tcs:y", "/TargetFile and /TargetConnectionString are both given", ""},
		{"@none", "response file none: ", ""},
		{"@loop", "response file loop: it names itself", ""},
		{"@open", `response file open: a " has no end`, ""},
		{"@bad", "response file bad: its text cannot be decoded", ""},
		{"@", "@ needs the name of a file", ""},
	} {
		r, err := Read(strings.Split(tc.line, "|"), env)
		e, ok := err.(*output.Error)
		if r == nil || !ok || e.Code != output.CodeUsageError || !strings.HasPrefix(e.Message, tc.message) || !strings.Contains(e.Hint, tc.hint) {
			t.Errorf("%s: %v (%+v)", tc.line, err, e)
		}
	}
}

func TestReadPasswords(t *testing.T) {
	const secret = "hunter2"
	env := func(stdin string) Env {
		return Env{Stdin: strings.NewReader(stdin), Getenv: func(n string) string { return map[string]string{"PW": secret}[n] }}
	}
	for _, line := range []string{
		"/a:Export|/sp:" + secret,
		"/a:Export|/SourcePasswordEnv:PW",
		"/a:Export|/SourcePasswordStdin",
	} {
		r, err := Read(strings.Split(line, "|"), env(secret+"\r\nmore\n"))
		if err != nil || r.SourcePassword != secret || r.TargetPassword != "" {
			t.Errorf("%s: %q, %v", line, r.SourcePassword, err)
		}
		if warned := len(r.Secrets) > 0; warned != strings.Contains(line, secret) {
			t.Errorf("%s: warned about %v", line, r.Secrets)
		}
		if a := strings.Join(r.AuditArgs(), " "); strings.Contains(a, secret) {
			t.Errorf("%s: the audit log has %s", line, a)
		}
	}
	r, err := Read([]string{"/a:Import", "/tp:" + secret}, Env{})
	if err != nil || r.TargetPassword != secret || r.SourcePassword != "" {
		t.Errorf("target: %q, %v", r.TargetPassword, err)
	}

	for _, tc := range []struct {
		line string
		code output.Code
	}{
		{"/a:Export|/sp:" + secret + "|/SourcePasswordEnv:PW", output.CodeUsageError},
		{"/a:Script|/SourcePasswordStdin|/TargetPasswordStdin", output.CodeUsageError},
		{"/a:Export|/SourcePasswordEnv:NONE", output.CodeAuthFailed},
		{"/a:Export|/SourcePasswordStdin", output.CodeAuthFailed},
		// A password cut at a space or written wrongly must not be shown.
		{"/a:Export|/sp:x|" + secret, output.CodeUsageError},
		{"/a:Export|/sp:x|/" + secret, output.CodeUsageError},
		{"/a:Export|/sp:x|-" + secret + ":y", output.CodeUsageError},
		{"/a:Export|/sp=" + secret, output.CodeUsageError},
		{"/a:Export|/SourcePasswort:" + secret, output.CodeUsageError},
		{"/a:Export|/sp:" + secret + "|/sp:" + secret, output.CodeUsageError},
	} {
		_, err := Read(strings.Split(tc.line, "|"), env(""))
		e, ok := err.(*output.Error)
		if !ok || e.Code != tc.code || strings.Contains(e.Message+e.Hint, secret) {
			t.Errorf("%s: %v", tc.line, err)
		}
	}
}

func TestSecretsAndAudit(t *testing.T) {
	r, err := Read([]string{"/a:Publish", "/sf:x.dacpac", "/tcs:Server=s;PWD = hunter2", "/at:tok", "/p:CommandTimeout=5", "/v:Key=hunter2", "/v:key=other"}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Secrets, []string{"TargetConnectionString", "AccessToken"}) {
		t.Errorf("secrets: %v", r.Secrets)
	}
	if got, want := fmt.Sprint(r.AuditArgs()), "[/Action:Publish /SourceFile:x.dacpac /TargetConnectionString:*** /AccessToken:*** /p:CommandTimeout /v:Key]"; got != want {
		t.Errorf("audit: %s\nwant   %s", got, want)
	}
	if len(r.Warnings) != 1 || r.Variables[0].Value != "hunter2" {
		t.Errorf("a variable given twice: %v, %v", r.Variables, r.Warnings)
	}
	r, err = Read([]string{"/a:Publish", "/tcs:Server=s;Trusted_Connection=yes", "/tmss:5", "/p:Storage=File"}, Env{})
	if err != nil || len(r.Secrets) != 0 || len(r.Warnings) != 2 {
		t.Errorf("%v: secrets %v, warnings %v", err, r.Secrets, r.Warnings)
	}
}

func TestReadHelpVersionFormat(t *testing.T) {
	for line, want := range map[string]Action{"": 0, "/?": 0, "/help": 0, "--help": 0, "/a:Inspect|/?": Inspect, "/a:Nope|/help|x": 0, "@none|/h": 0} {
		r, err := Read(strings.Split(line, "|"), Env{ReadFile: files(nil)})
		if line == "@none|/h" { // what follows the file is not reached
			if err == nil {
				t.Errorf("%s: no error", line)
			}
			continue
		}
		if err != nil || !r.Help || r.Action != want {
			t.Errorf("%q: help %v about %v, %v", line, r.Help, r.Action, err)
		}
	}
	if r, err := Read([]string{"/a:Script", "/version"}, Env{}); err != nil || !r.Version {
		t.Errorf("/version: %v, %v", r.Version, err)
	}
	r, err := Read([]string{"/nope", "/OutputFormat:JSON"}, Env{})
	if err == nil || r.Format() != output.FormatJSON {
		t.Errorf("the format of an error: %v, %v", r.Format(), err)
	}
}

// TestTables checks what the code relies on in the tables.
func TestTables(t *testing.T) {
	names := map[string]bool{"?": true, "h": true, "help": true, "version": true}
	for _, p := range parameters {
		for _, n := range []string{p.name, p.short} {
			n = strings.ToLower(n)
			if n != "" && names[n] {
				t.Errorf("/%s: a second one", n)
			}
			names[n] = true
		}
		if p.help == "" || p.actions == 0 || (p.kind == choice) != (len(p.values) > 0) {
			t.Errorf("/%s: %+v", p.name, p)
		}
	}
	for _, a := range actions {
		seen := map[string]bool{}
		for _, p := range properties {
			if p.actions&a.action == 0 {
				continue
			}
			if seen[strings.ToLower(p.name)] {
				t.Errorf("%s: a second /p:%s", a.name, p.name)
			}
			seen[strings.ToLower(p.name)] = true
			if p.def != "" {
				if v, ok := p.kind.parse(p.def, p.values); !ok || v != p.def {
					t.Errorf("/p:%s: default %q", p.name, p.def)
				}
			}
		}
		if h := Help(a.action); !strings.Contains(h, a.help) || (a.run == nil) != strings.Contains(h, "not available") {
			t.Errorf("help of %s:\n%s", a.name, h)
		}
	}
}
