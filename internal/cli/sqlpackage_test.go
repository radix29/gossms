package cli

import (
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/version"
)

func TestSQLPackage(t *testing.T) {
	stableVersion(t)
	general := runMain(t, "sqlpackage", "/?")
	if general.exit != 0 || !strings.HasPrefix(general.stdout, "Usage: gossms sqlpackage /Action:") {
		t.Fatalf("/?: exit %d\n%s", general.exit, general.stdout)
	}
	for _, argv := range [][]string{{"help", "sqlpackage"}, {"sqlpackage"}, {"sqlpackage", "--help"}} {
		if r := runMain(t, argv...); r.exit != 0 || r.stdout != general.stdout {
			t.Errorf("%v differs from /?:\n%s", argv, r.stdout)
		}
	}
	if r := runMain(t, "sqlpackage", "/version"); r.stdout != version.Version+"\n" {
		t.Errorf("/version: %q", r.stdout)
	}

	// An error comes in the format asked for, wherever that stands.
	r := runMain(t, "sqlpackage", "/a:Inspect", "/nope:1", "/OutputFormat:json")
	env := envelope(t, r.stdout)
	if r.exit != 2 || env["command"] != "sqlpackage" || firstError(t, env)["code"] != "USAGE_ERROR" {
		t.Errorf("exit %d\n%s", r.exit, r.stdout)
	}
	if r := runMain(t, "sqlpackage", "/a:Inspect", "/sf:/no/such.dacpac"); r.exit != 2 || !strings.Contains(r.stderr, "such.dacpac") {
		t.Errorf("no file: exit %d, %s", r.exit, r.stderr)
	}
	if r := runMain(t, "-o", "json", "sqlpackage", "/a:Inspect"); r.exit != 2 || !strings.Contains(r.stdout, "takes no option before its name") {
		t.Errorf("an option first: exit %d\n%s", r.exit, r.stdout)
	}
}

// TestSQLPackagePasswordWarning: a password on the command line is accepted, warned
// about on stderr, and shown nowhere.
func TestSQLPackagePasswordWarning(t *testing.T) {
	r := runMain(t, "sqlpackage", "/a:Export", "/sp:hunter2", "/tf:x")
	if !strings.HasPrefix(r.stderr, "gossms: warning: /SourcePassword ") || !strings.Contains(r.stderr, "/SourcePasswordEnv:") {
		t.Errorf("stderr: %s", r.stderr)
	}
	if strings.Contains(r.stdout+r.stderr, "hunter2") {
		t.Errorf("the password is shown:\n%s%s", r.stdout, r.stderr)
	}
}
