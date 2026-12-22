//go:build livedb

// Live check that Policy Management's right sets say what the server does.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyRights -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// Creates and drops its own throwaway logins and msdb users; every policy
// write runs in a transaction that is rolled back.
package tui

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
)

func TestLivePolicyRightsMatchTheServer(t *testing.T) {
	sa, ctx := livePropConn(t)
	raw, err := sql.Open("sqlserver", *liveDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer raw.Close()

	cfg, err := sa.Server.Policies().Configuration(ctx)
	if err != nil {
		t.Fatalf("Configuration: %v", err)
	}
	const (
		login    = "gossms_live_policy_gate"
		password = "Gate-probe-7x!"
		drop     = `IF SUSER_ID('` + login + `') IS NOT NULL DROP LOGIN [` + login + `];
EXEC msdb.sys.sp_executesql N'IF USER_ID(''` + login + `'') IS NOT NULL DROP USER [` + login + `]'`
	)
	rollback := errors.New("rolled back on purpose")

	for _, tc := range []struct {
		name          string
		setup         string // run in msdb, after the login and its user exist
		write, enable bool
	}{
		{"public", ``, false, false},
		{"PolicyAdministratorRole", `ALTER ROLE PolicyAdministratorRole ADD MEMBER [` + login + `]`, true, false},
		{"SQLAgentOperatorRole", `ALTER ROLE SQLAgentOperatorRole ADD MEMBER [` + login + `]`, false, false},
		{"msdb db_owner", `ALTER ROLE db_owner ADD MEMBER [` + login + `]`, false, false},
		{"CONTROL SERVER", `USE master; GRANT CONTROL SERVER TO [` + login + `]`, false, false},
		{"sysadmin", `ALTER SERVER ROLE sysadmin ADD MEMBER [` + login + `]`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := func(q string) {
				t.Helper()
				if _, err := raw.ExecContext(ctx, q); err != nil {
					t.Fatalf("exec %.60q: %v", q, err)
				}
			}
			exec(drop)
			t.Cleanup(func() {
				if _, err := raw.ExecContext(context.Background(), drop); err != nil {
					t.Errorf("cleanup: %v", err)
				}
			})
			exec(`CREATE LOGIN [` + login + `] WITH PASSWORD = '` + password + `', CHECK_POLICY = OFF;
EXEC msdb.sys.sp_executesql N'CREATE USER [` + login + `] FOR LOGIN [` + login + `]; ` + tc.setup + `'`)

			opts := sa.Opts
			opts.User, opts.Password = login, password
			sc, err := db.Connect(ctx, opts, db.RoleExplorer)
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			// Closed before the login is dropped, which a session refuses.
			defer sc.Close()
			if !sc.DatabaseCapabilities(ctx, "msdb").Probed() || !sc.Capabilities().Probed() {
				t.Fatal("the login was not probed; the gate would fail open and prove nothing")
			}

			pm := sc.Server.Policies()
			// accepted runs write and undoes it.
			accepted := func(what string, write func(context.Context) error) bool {
				t.Helper()
				err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
					if err := write(ctx); err != nil {
						return err
					}
					return rollback
				})
				if errors.Is(err, rollback) {
					return true
				}
				se, ok := gosmo.AsSQLError(err)
				if !ok || se.Number != 229 && se.Number != 15003 && se.Number != 15151 {
					t.Errorf("%s: %v, want a permission refusal", what, err)
				}
				return false
			}
			check := func(what string, want bool, rights []gate.Right, write func(context.Context) error) {
				t.Helper()
				if got := accepted(what, write); got != want {
					t.Errorf("%s: the server accepted it: %v, want %v", what, got, want)
				}
				if got := gate.Allows(sc, "", rights...); got != want {
					t.Errorf("%s: the gate allows it: %v, want %v", what, got, want)
				}
			}
			check("create a category", tc.write, gate.PolicyWriteRights(), func(ctx context.Context) error {
				_, err := pm.CreateCategory(ctx, gosmo.CreatePolicyCategoryRequest{Name: login})
				return err
			})
			check("set log on success", tc.write, gate.PolicyWriteRights(), func(ctx context.Context) error {
				return pm.SetConfiguration(ctx, gosmo.PolicyConfigurationChanges{LogOnSuccess: new(cfg.LogOnSuccess)})
			})
			check("set enabled", tc.enable, gate.PolicyEnableRights(), func(ctx context.Context) error {
				return pm.SetConfiguration(ctx, gosmo.PolicyConfigurationChanges{Enabled: new(cfg.Enabled)})
			})
			// No gate on the node: every login that enters msdb lists policies.
			if _, err := pm.Policies(ctx); err != nil {
				t.Errorf("list policies: %v", err)
			}
		})
	}
}
