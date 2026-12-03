//go:build livedb

// Live check of --max-rows-affected's server-side target check against the
// two cases that commit over the limit without it (docs/cli.md §
// Transactions): an ON DELETE CASCADE foreign key and a SET NOCOUNT ON
// trigger. It creates a throwaway database and drops it.
//
//	go test -tags livedb ./internal/cli/cmd/ -run TestLiveWriteTargets -v \
//	  -live-server win10cli -live-user sa -live-password PASS
//
// Skipped without the flags.
package cmd

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/radix29/gossms/internal/cli/safety"
	"github.com/radix29/gossms/internal/cli/spec"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
)

var (
	liveServer   = flag.String("live-server", "", "instance for the live tests")
	liveUser     = flag.String("live-user", "", "login for -live-server")
	livePassword = flag.String("live-password", "", "password for -live-user")
)

func TestLiveWriteTargets(t *testing.T) {
	if *liveServer == "" || *liveUser == "" {
		t.Skip("no -live-server/-live-user given")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, config.Connection{Server: *liveServer, User: *liveUser, Password: *livePassword,
		TrustServerCertificate: true, Encrypt: config.EncryptMandatory}, db.RoleCLI)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	pool := sc.Server.DB()
	name := fmt.Sprintf("zz_gossms_writes_%d", time.Now().UnixNano())
	if _, err := pool.ExecContext(ctx, "CREATE DATABASE ["+name+"]"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		drop := context.Background()
		pool.ExecContext(drop, "ALTER DATABASE ["+name+"] SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
		if _, err := pool.ExecContext(drop, "DROP DATABASE ["+name+"]"); err != nil {
			t.Errorf("drop %s: %v", name, err)
		}
	}()
	for _, q := range []string{
		"CREATE TABLE dbo.p (id INT PRIMARY KEY, a INT)",
		"CREATE TABLE dbo.c (id INT PRIMARY KEY, p INT CONSTRAINT fk_c_p REFERENCES dbo.p (id) ON DELETE CASCADE)",
		"CREATE TABLE dbo.au (id INT PRIMARY KEY, a INT)",
		"CREATE TABLE dbo.au_log (n INT)",
		"CREATE TRIGGER dbo.tr_au ON dbo.au AFTER UPDATE AS SET NOCOUNT ON; INSERT dbo.au_log SELECT 1",
		"CREATE TABLE dbo.plain (id INT PRIMARY KEY)",
	} {
		if _, err := pool.ExecContext(ctx, "USE ["+name+"]; EXEC (N'"+strings.ReplaceAll(q, "'", "''")+"')"); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	p := safety.Policy{Allow: spec.ClassWrite, Transaction: true, MaxRowsAffected: true}
	for _, tc := range []struct {
		script, want string // want: the refusal's statements, "" for none
	}{
		{"DELETE [" + name + "].dbo.p WHERE id = 1",
			"DELETE [" + name + "].dbo.p (line 1): foreign key [fk_c_p] on [dbo].[c] is ON DELETE CASCADE"},
		{"UPDATE [" + name + "].dbo.au SET a = 1",
			"UPDATE [" + name + "].dbo.au (line 1): [dbo].[au] has trigger [dbo].[tr_au]"},
		{"UPDATE [" + name + "].dbo.p SET a = 1", ""},
		{"INSERT [" + name + "].dbo.au VALUES (1, 1)", ""},
		{"USE [" + name + "]\nDELETE dbo.plain", ""},
		{"USE [" + name + "]\nDELETE dbo.nope", "DELETE dbo.nope (line 2): no table by that name in"},
	} {
		sc2 := safety.Classify(tc.script)
		if b := safety.Check(sc2, p); b != nil {
			t.Fatalf("%q: refused offline: %s", tc.script, b.Message)
		}
		b, err := checkWriteTargets(ctx, sc.Server, sc2, tc.script, p)
		if err != nil {
			t.Fatalf("%q: %v", tc.script, err)
		}
		switch {
		case tc.want == "" && b != nil:
			t.Errorf("%q: refused: %s", tc.script, b.Describe())
		case tc.want != "" && (b == nil || !strings.HasPrefix(b.Describe(), tc.want)):
			t.Errorf("%q: refusal %v, want %q", tc.script, b, tc.want)
		}
	}

	// A login with DELETE on p alone cannot see fk_c_p, yet its cascade runs:
	// the check refuses the write as unprovable. db_datareader shows every
	// table, so the key itself is named again.
	login := name + "_l"
	const pw = "Zz_gossms!9w"
	if _, err := pool.ExecContext(ctx, "CREATE LOGIN ["+login+"] WITH PASSWORD = N'"+pw+"', CHECK_POLICY = OFF"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := pool.ExecContext(context.Background(), "DROP LOGIN ["+login+"]"); err != nil {
			t.Errorf("drop login: %v", err)
		}
	}()
	for _, q := range []string{
		"CREATE USER [" + login + "] FOR LOGIN [" + login + "]",
		"GRANT SELECT, DELETE ON dbo.p TO [" + login + "]",
		"GRANT SELECT, DELETE ON dbo.plain TO [" + login + "]",
	} {
		if _, err := pool.ExecContext(ctx, "USE ["+name+"]; EXEC (N'"+strings.ReplaceAll(q, "'", "''")+"')"); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	lc, err := db.Connect(ctx, config.Connection{Server: *liveServer, Database: name, User: login, Password: pw,
		TrustServerCertificate: true, Encrypt: config.EncryptMandatory}, db.RoleCLI)
	if err != nil {
		t.Fatal(err)
	}
	defer lc.Close()
	limited := func(script, want string) {
		t.Helper()
		sc2 := safety.Classify(script)
		b, err := checkWriteTargets(ctx, lc.Server, sc2, script, p)
		switch {
		case err != nil:
			t.Errorf("%q as %s: %v", script, login, err)
		case want == "" && b != nil:
			t.Errorf("%q as %s: refused: %s", script, login, b.Describe())
		case want != "" && (b == nil || !strings.HasPrefix(b.Describe(), want)):
			t.Errorf("%q as %s: refusal %v, want %q", script, login, b, want)
		}
	}
	limited("DELETE dbo.p WHERE id = 1", "DELETE dbo.p (line 1): foreign keys referencing [dbo].[p] on tables the login cannot see are not visible")
	limited("DELETE dbo.plain", "")
	if _, err := pool.ExecContext(ctx, "USE ["+name+"]; ALTER ROLE db_datareader ADD MEMBER ["+login+"]"); err != nil {
		t.Fatal(err)
	}
	limited("DELETE dbo.p WHERE id = 1", "DELETE dbo.p (line 1): foreign key [fk_c_p] on [dbo].[c] is ON DELETE CASCADE")
}
