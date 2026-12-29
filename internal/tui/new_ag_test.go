package tui

import (
	"context"
	"database/sql/driver"
	"fmt"
	"github.com/radix29/gosmo/gosmotest"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// New Availability Group's real risk is not the statement text — gosmo pins
// that — but the two things only this layer knows: which of three instances
// each statement belongs to, and which combinations the cluster type forbids.

func newAGReplicaPair() []*newAGReplica {
	return []*newAGReplica{
		{name: "ubusql1", endpointURL: "tcp://ubusql1:5022", failoverMode: "EXTERNAL", seedingMode: "AUTOMATIC", isPrimary: true},
		{name: "ubusql2", endpointURL: "tcp://ubusql2:5022", failoverMode: "EXTERNAL", seedingMode: "AUTOMATIC"},
	}
}

func TestValidateNewAG(t *testing.T) {
	existing := newNameSet("", "aag1")
	tests := []struct {
		name        string
		groupName   string
		clusterType string
		edit        func([]*newAGReplica) []*newAGReplica
		wantErr     string
	}{
		{name: "valid external", groupName: "AAG2", clusterType: "EXTERNAL"},
		{name: "valid none", groupName: "AAG2", clusterType: "NONE", edit: func(rs []*newAGReplica) []*newAGReplica {
			for _, r := range rs {
				r.failoverMode = "MANUAL"
			}
			return rs
		}},
		{name: "no name", clusterType: "EXTERNAL", wantErr: "name is required"},
		// Matched case-insensitively: SQL Server group names are, and letting
		// a differently-cased duplicate through just moves the error to CREATE.
		{name: "duplicate name", groupName: "aAg1", clusterType: "EXTERNAL", wantErr: "already exists"},
		{name: "only the primary", groupName: "AAG2", clusterType: "EXTERNAL",
			edit:    func(rs []*newAGReplica) []*newAGReplica { return rs[:1] },
			wantErr: "at least one secondary"},
		// The rule that costs a real CREATE if it is missed: EXTERNAL forbids
		// every failover mode but EXTERNAL, and the server's error says
		// neither which replica nor why.
		{name: "external with manual failover", groupName: "AAG2", clusterType: "EXTERNAL",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				rs[1].failoverMode = "MANUAL"
				return rs
			},
			wantErr: "ubusql2 cannot use failover mode MANUAL"},
		// CLUSTER_TYPE = NONE takes MANUAL and nothing else — not just "not
		// automatic". EXTERNAL here is the case the first version of this
		// check let through, and the server answered with Msg 47101.
		{name: "none with automatic failover", groupName: "AAG2", clusterType: "NONE",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				rs[1].failoverMode = "AUTOMATIC"
				return rs
			},
			wantErr: "no cluster manager"},
		{name: "none with external failover", groupName: "AAG2", clusterType: "NONE",
			wantErr: "set it to MANUAL"},
		{name: "wsfc with external failover", groupName: "AAG2", clusterType: "WSFC",
			wantErr: "set it to MANUAL or AUTOMATIC"},
		{name: "wsfc with automatic failover", groupName: "AAG2", clusterType: "WSFC",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				for _, r := range rs {
					r.failoverMode = "AUTOMATIC"
				}
				return rs
			}},
		{name: "configuration-only replica", groupName: "AAG2", clusterType: "EXTERNAL",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				rs[1].availabilityMode, rs[1].failoverMode = "CONFIGURATION_ONLY", "MANUAL"
				return rs
			}},
		// Msg 47114 otherwise.
		{name: "configuration-only without an external cluster", groupName: "AAG2", clusterType: "NONE",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				rs[0].failoverMode = "MANUAL"
				rs[1].availabilityMode, rs[1].failoverMode = "CONFIGURATION_ONLY", "MANUAL"
				return rs
			},
			wantErr: "only cluster type EXTERNAL"},
		{name: "replica with no endpoint", groupName: "AAG2", clusterType: "EXTERNAL",
			edit: func(rs []*newAGReplica) []*newAGReplica {
				rs[1].endpointURL = ""
				return rs
			},
			wantErr: "no endpoint URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			replicas := newAGReplicaPair()
			if tt.edit != nil {
				replicas = tt.edit(replicas)
			}
			err := validateNewAG(tt.groupName, tt.clusterType, replicas, existing)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateNewAG: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("accepted %s", tt.name)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

// The request is assembled from two pages' state; the parts worth pinning are
// the ones a plain field copy would get wrong.
func TestNewAGRequest(t *testing.T) {
	d := &NewAGDialog{
		groupName:        "  AAG2  ",
		clusterType:      "EXTERNAL",
		requiredSync:     new(0),
		dbFailover:       true,
		backupPreference: "SECONDARY_ONLY",
		replicas:         newAGReplicaPair(),
		databases: []newAGDatabase{
			{name: "testdb_1", included: true},
			{name: "scratch"},
			{name: "payroll", included: true},
		},
	}
	d.replicas[1].backupPriority = 0

	req, err := d.request()
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if req.Name != "AAG2" {
		t.Errorf("name = %q, want the trimmed %q", req.Name, "AAG2")
	}
	// Zero is a real value for this option and gosmo omits it only when nil,
	// so the dialog's 0 has to survive as 0.
	if n := req.RequiredSynchronizedSecondariesToCommit; n == nil || *n != 0 {
		t.Errorf("required synchronized secondaries = %v, want 0", n)
	}
	if got, want := strings.Join(req.Databases, ","), "testdb_1,payroll"; got != want {
		t.Errorf("databases = %q, want only the included ones %q", got, want)
	}
	if len(req.Replicas) != 2 || req.Replicas[0].ServerName != "ubusql1" {
		t.Fatalf("replicas = %+v, want the primary first", req.Replicas)
	}
	// Backup priority is the Backup Preferences page's, carried on the same
	// replica the General page edits — one CREATE, not a create plus an ALTER.
	if req.Replicas[1].BackupPriority != 0 {
		t.Errorf("secondary backup priority = %d, want the page's 0",
			req.Replicas[1].BackupPriority)
	}
	if req.AutomatedBackupPreference != "SECONDARY_ONLY" {
		t.Errorf("backup preference = %q, want the page's", req.AutomatedBackupPreference)
	}
}

// newAGPagesOn builds New Availability Group's pages as the prefetch of an
// instance of the given major version would, with one secondary added, and
// returns the request the General page then produces.
func newAGPagesOn(t *testing.T, major int) (*NewAGDialog, gosmo.CreateAvailabilityGroupRequest) {
	t.Helper()
	d := &NewAGDialog{}
	d.pages = []string{"General", "Backup Preferences"}
	d.forms = make([]*propsheet.Form, 2)
	d.applyFns = make([]propApply, 2)
	d.buildPages(&newAGPrefetch{
		primaryName: "ubusql1", primaryEndpoint: "tcp://ubusql1:5022",
		existingGroups: newNameSet(""), info: &gosmo.ServerInfo{VersionMajor: major},
	})
	d.replicas = append(d.replicas, &newAGReplica{name: "ubusql2", endpointURL: "tcp://ubusql2:5022",
		failoverMode: d.replicas[0].failoverMode, seedingMode: "AUTOMATIC"})
	req, err := d.request()
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Name = "AAG2"
	if err := validateNewAG(req.Name, d.clusterType, d.replicas, newNameSet("")); err != nil {
		t.Fatalf("the page's defaults do not validate: %v", err)
	}
	return d, req
}

// X7: CLUSTER_TYPE, REQUIRED_SYNCHRONIZED_SECONDARIES_TO_COMMIT and FAILOVER_MODE
// = EXTERNAL are 2017 syntax and CONTAINED is 2022's, so a page offering them
// everywhere made every create on SQL Server 2016 a syntax error. The page's
// untouched defaults must give a CREATE the instance parses — gosmo refuses one
// it cannot, so the scripted create succeeding is the assertion.
func TestNewAGOffersOnlyWhatTheVersionCanCreate(t *testing.T) {
	for _, tt := range []struct {
		major                 int
		wantRows, absentRows  []string
		wantIn, absentFromSQL []string
	}{
		{13, nil, []string{"Required sync secondaries", "Contained"},
			[]string{"FAILOVER_MODE = MANUAL"}, []string{"CLUSTER_TYPE", "REQUIRED_SYNCHRONIZED", "EXTERNAL", "CONTAINED"}},
		{14, []string{"Required sync secondaries"}, []string{"Contained"},
			[]string{"CLUSTER_TYPE = EXTERNAL", "REQUIRED_SYNCHRONIZED_SECONDARIES_TO_COMMIT = 0", "FAILOVER_MODE = EXTERNAL"}, nil},
		{16, []string{"Required sync secondaries", "Contained"}, nil, []string{"CLUSTER_TYPE = EXTERNAL"}, nil},
		{0, []string{"Required sync secondaries", "Contained"}, nil, []string{"CLUSTER_TYPE = EXTERNAL"}, nil},
	} {
		t.Run(fmt.Sprint(tt.major), func(t *testing.T) {
			d, req := newAGPagesOn(t, tt.major)
			labels := rowLabels(d.forms[0])
			for _, l := range tt.wantRows {
				if !slicesContains(labels, l) {
					t.Errorf("General page lacks %q: %v", l, labels)
				}
			}
			for _, l := range tt.absentRows {
				if slicesContains(labels, l) {
					t.Errorf("General page offers %q, which this version cannot create", l)
				}
			}

			sc, _ := newGConnWith(t, func(i *gosmotest.Info) {
				if tt.major != 0 {
					i.ProductVersion = fmt.Sprintf("%d.0.6300.2", tt.major)
				}
			})
			ctx, script := gosmo.WithScript(context.Background())
			if _, err := sc.Server.CreateAvailabilityGroup(ctx, req); err != nil {
				t.Fatalf("CreateAvailabilityGroup on major %d: %v", tt.major, err)
			}
			got := strings.Join(script.Statements(), "\n")
			for _, w := range tt.wantIn {
				if !strings.Contains(got, w) {
					t.Errorf("statement lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tt.absentFromSQL {
				if strings.Contains(got, w) {
					t.Errorf("statement carries %q, which major %d cannot parse:\n%s", w, tt.major, got)
				}
			}
		})
	}
}

// CREATE runs on the instance the dialog is connected to, so a replica list
// whose first entry is not that instance would create the group with the wrong
// primary — silently, since SQL Server does not check the order against
// anything.
func TestNewAGRequestRequiresThePrimaryFirst(t *testing.T) {
	d := &NewAGDialog{groupName: "AAG2", replicas: newAGReplicaPair()}
	d.replicas[0].isPrimary = false
	if _, err := d.request(); err == nil {
		t.Fatal("accepted a replica list that does not start with the local instance")
	}
}

// scriptNewAG runs New Availability Group's pipeline under Script Changes. No
// peer is reachable: the script is what the user takes to the secondaries.
func scriptNewAG(t *testing.T, edit func([]*newAGReplica) []*newAGReplica) string {
	t.Helper()
	local, _ := newGConn(t)
	d := agDialogWithPeer(t, local, nil)
	if edit != nil {
		d.replicas = edit(d.replicas)
	}
	scriptCtx, script := gosmo.WithScript(context.Background())
	if err := d.createGroup(scriptCtx, agTestRequest(t, d)); err != nil {
		t.Fatalf("createGroup under WithScript: %v", err)
	}
	return multiInstanceScript("New Availability Group", script)
}

// The script is several instances' worth of statements in one window. Without
// the per-instance labels, running it whole against the primary either errors
// or joins the primary to its own group.
func TestNewAGScriptLabelsEachInstance(t *testing.T) {
	got := scriptNewAG(t, nil)

	// The CREATE belongs to the local instance; the JOIN and GRANT after it to
	// the secondary, each in a batch of its own.
	wantOrder := []string{
		"-- on FAKE\\SQL\nCREATE AVAILABILITY GROUP [AAG2]", "\nGO\n",
		"-- on ubusql2\nALTER AVAILABILITY GROUP [AAG2] JOIN", "\nGO\n",
		"\nALTER AVAILABILITY GROUP [AAG2] GRANT CREATE ANY DATABASE", "\nGO\n",
	}
	pos := 0
	for _, want := range wantOrder {
		i := strings.Index(got[pos:], want)
		if i < 0 {
			t.Fatalf("script is missing %q after position %d:\n%s", want, pos, got)
		}
		pos += i + len(want)
	}
}

// A MANUAL-seeding secondary gets no GRANT. The positional labels this
// replaced shifted every label after such a replica; the collector records
// each statement's instance where it is captured, so nothing can shift.
func TestNewAGScriptWithManualSeedingSecondaries(t *testing.T) {
	got := scriptNewAG(t, func(rs []*newAGReplica) []*newAGReplica {
		rs[1].seedingMode = "MANUAL"
		return append(rs, &newAGReplica{name: "ubusql3", endpointURL: "tcp://ubusql3:5022", failoverMode: "EXTERNAL", seedingMode: "AUTOMATIC"})
	})
	if strings.Contains(got, "(unknown instance)") {
		t.Errorf("script labelled a statement as unknown:\n%s", got)
	}
	// ubusql2's run is its JOIN alone; the only GRANT is ubusql3's.
	if !strings.Contains(got, "-- on ubusql2\nALTER AVAILABILITY GROUP [AAG2] JOIN WITH (CLUSTER_TYPE = EXTERNAL)\nGO\n\n-- on ubusql3\n") {
		t.Errorf("the MANUAL secondary's run is not its JOIN alone:\n%s", got)
	}
	_, after, _ := strings.Cut(got, "-- on ubusql3\n")
	if !strings.Contains(after, "GRANT CREATE ANY DATABASE") || strings.Count(got, "GRANT CREATE ANY DATABASE") != 1 {
		t.Errorf("want exactly one GRANT, under ubusql3:\n%s", got)
	}
}

// A configuration-only replica holds no databases: every option but its session
// timeout is refused (Msg 47110), and there is nothing to grant.
func TestNewAGScriptWithAConfigurationOnlyReplica(t *testing.T) {
	got := scriptNewAG(t, func(rs []*newAGReplica) []*newAGReplica {
		rs[1].availabilityMode, rs[1].sessionTimeout, rs[1].backupPriority = "CONFIGURATION_ONLY", 12, 50
		return rs
	})
	if want := "N'ubusql2' WITH (ENDPOINT_URL = N'tcp://ubusql2:5022', AVAILABILITY_MODE = CONFIGURATION_ONLY, SESSION_TIMEOUT = 12)"; !strings.Contains(got, want) {
		t.Errorf("script lacks %s:\n%s", want, got)
	}
	if !strings.Contains(got, "JOIN WITH (CLUSTER_TYPE = EXTERNAL)") || strings.Contains(got, "GRANT CREATE ANY DATABASE") {
		t.Errorf("want the replica joined and granted nothing:\n%s", got)
	}
}

// New Availability Group is reachable only from the Availability Groups
// folder's context menu.
func TestAvailabilityGroupsFolderOffersNewGroup(t *testing.T) {
	node := &explorerNode{}
	node.data.Type = NodeAvailabilityGroups
	if labels := menuLabels(t, node); !slicesContains(labels, "New Availability Group...") {
		t.Errorf("Availability Groups folder menu = %v, want a New Availability Group... item", labels)
	}
}

// The endpoint URL became editable so an instance whose short name the other
// replicas cannot resolve can be given its FQDN — which also makes it the one
// field in the dialog a typo reaches the server through. ADD REPLICA stores a
// malformed URL without complaint and the replica then never connects, so the
// refusal has to happen here.
func TestValidateEndpointURL(t *testing.T) {
	good := []string{
		"tcp://ubusql1:5022",
		"TCP://ubusql1:5022",
		"tcp://sqlnode1.corp.example.com:5022",
		"tcp://10.0.0.7:5022",
		"tcp://[fe80::1]:5022",
	}
	for _, u := range good {
		if err := validateEndpointURL(u); err != nil {
			t.Errorf("validateEndpointURL(%q) = %v, want nil", u, err)
		}
	}
	bad := []string{
		"",                    // never connected, or cleared
		"ubusql1:5022",        // the scheme is not optional
		"http://ubusql1:5022", // mirroring endpoints are TCP only
		"tcp://ubusql1",       // no port
		"tcp://:5022",         // no host
		"tcp://ubusql1:abc",   // port is not a number
		"tcp://ubusql1:0",     // out of range
		"tcp://ubusql1:70000",
		"tcp://fe80::1:5022", // IPv6 without brackets
		"tcp://[fe80::1]",    // IPv6 without a port
	}
	for _, u := range bad {
		if err := validateEndpointURL(u); err == nil {
			t.Errorf("validateEndpointURL(%q) = nil, want an error", u)
		}
	}
}

// A hand-typed URL must not let the dialog skip Connect: the endpoint still has
// to have been read from the instance, which is what proves it exists and is
// STARTED. Connect is what sets the name, so an empty name is the tell.
func TestAddReplicaStillNeedsConnectDespiteAnEditableURL(t *testing.T) {
	pf := &agAddReplicaPrefetch{clusterType: "EXTERNAL", existing: map[string]bool{}}
	r := newAGReplica{endpointURL: "tcp://ubusql2:5022", failoverMode: "EXTERNAL"}
	err := validateAddReplica(r, pf)
	if err == nil {
		t.Fatal("validateAddReplica accepted a typed URL with no connected instance")
	}
	if !strings.Contains(err.Error(), "Connect") {
		t.Errorf("error = %q, want it to name Connect", err)
	}
}

// -- the create-time preflight -----------------------------------------------
//
// Every check below is a state that makes ALTER ... JOIN fail on a secondary
// *after* CREATE has already succeeded on the primary — the shape that leaves a
// real group missing a replica. The peer is reached through the dialog's peerFor
// seam, since a test cannot open a second connection.

// newGPeer is one instance as a would-be replica: ubusql2, with Always On
// enabled or not, answering the scripted responses.
func newGPeer(t *testing.T, hadr bool, responses ...fakeResponse) *db.ServerConn {
	t.Helper()
	sc, _ := newGConnWith(t, func(i *gosmotest.Info) {
		i.Name, i.HADREnabled = "ubusql2", hadr
	}, responses...)
	return sc
}

// agPeerResponses scripts a would-be replica's database mirroring endpoint.
func agPeerResponses(epName string, port int64, state string) []fakeResponse {
	var out []fakeResponse
	if epName != "" {
		out = append(out, fakeResponse{match: "sys.database_mirroring_endpoints", cols: 8, rows: [][]driver.Value{
			{epName, port, state, "ALL", true, "AES", "CERTIFICATE", "sa"},
		}})
	} else {
		out = append(out, fakeResponse{match: "sys.database_mirroring_endpoints", cols: 8})
	}
	return out
}

// agDialogWithPeer builds a New AG dialog whose one secondary resolves to peer.
// agTestRequest is the request preflight would build from d's state.
func agTestRequest(t *testing.T, d *NewAGDialog) gosmo.CreateAvailabilityGroupRequest {
	t.Helper()
	req, err := d.request()
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return req
}

func agDialogWithPeer(t *testing.T, local *db.ServerConn, peer *db.ServerConn) *NewAGDialog {
	t.Helper()
	d := &NewAGDialog{groupName: "AAG2", clusterType: "EXTERNAL", replicas: newAGReplicaPair()}
	d.sc = local
	d.ctx = context.Background()
	d.peerFor = func(_ context.Context, name string) (*db.ServerConn, error) {
		if name == "ubusql2" {
			return peer, nil
		}
		return local, nil
	}
	return d
}

func TestPreflightPassesAReplicaThatCouldJoin(t *testing.T) {
	local, _ := newGConn(t)
	peer := newGPeer(t, true, agPeerResponses("AGEP", 5022, "STARTED")...)
	d := agDialogWithPeer(t, local, peer)

	if err := d.preflightReplicas(context.Background(), agTestRequest(t, d)); err != nil {
		t.Errorf("a replica that could join was refused: %v", err)
	}
}

func TestPreflightRefusesTheReplicaStatesThatBreakTheJoin(t *testing.T) {
	for _, tt := range []struct {
		name      string
		hadr      bool
		responses []fakeResponse
		want      string
	}{
		{"always on off there", false, agPeerResponses("AGEP", 5022, "STARTED"), "Always On is not enabled"},
		{"no endpoint", true, agPeerResponses("", 0, ""), "no database mirroring endpoint"},
		{"endpoint stopped", true, agPeerResponses("AGEP", 5022, "STOPPED"), "not STARTED"},
		// Added at 5022, moved since: the CREATE would name an address nothing
		// answers on, and the group comes up looking right and never connects.
		{"endpoint moved", true, agPeerResponses("AGEP", 5023, "STARTED"), "is now tcp://ubusql2:5023"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			local, _ := newGConn(t)
			peer := newGPeer(t, tt.hadr, tt.responses...)
			d := agDialogWithPeer(t, local, peer)

			err := d.preflightReplicas(context.Background(), agTestRequest(t, d))
			if err == nil {
				t.Fatal("the preflight passed a replica that cannot join")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to mention %q", err, tt.want)
			}
			if !strings.Contains(err.Error(), "Nothing was created") {
				t.Errorf("error = %q, want it to say nothing was created", err)
			}
		})
	}
}

// TestPreflightRefusesAPeerThatMayNotJoin. Allows, not Has — a peer whose probe
// never ran answers unknown and is let through, which is what the passing test
// above relies on; only a measured denial refuses.
func TestPreflightRefusesAPeerThatMayNotJoin(t *testing.T) {
	local, _ := newGConn(t)
	responses := append(agPeerResponses("AGEP", 5022, "STARTED"),
		capabilityResponses(true, nil, []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil)...)
	peer := newGPeer(t, true, responses...)
	peer.ProbeCapabilities(peer.Server.Context())

	d := agDialogWithPeer(t, local, peer)
	err := d.preflightReplicas(context.Background(), agTestRequest(t, d))
	if err == nil || !strings.Contains(err.Error(), "ALTER ANY AVAILABILITY GROUP") {
		t.Fatalf("error = %v, want a refusal naming the permission", err)
	}
}

// TestNothingIsCreatedWhenThePreflightFails is the point of the whole thing:
// the CREATE must not reach the primary. Asserted on the statements, because a
// dialog that ran the CREATE and then reported the JOIN problem would return
// an error that reads almost the same.
func TestNothingIsCreatedWhenThePreflightFails(t *testing.T) {
	local, inst := newGConn(t)
	peer := newGPeer(t, false, agPeerResponses("AGEP", 5022, "STARTED")...)
	d := agDialogWithPeer(t, local, peer)

	if err := d.createGroup(context.Background(), agTestRequest(t, d)); err == nil {
		t.Fatal("createGroup succeeded with a replica that cannot join")
	}
	for _, stmt := range inst.Statements() {
		if strings.Contains(strings.ToUpper(stmt), "CREATE AVAILABILITY GROUP") {
			t.Errorf("the group was created despite the preflight failing:\n%s", stmt)
		}
	}
}

// TestScriptChangesSkipsThePreflight. The script is what the user takes to the
// other instances, and is asked for precisely when they are not all up yet — a
// preflight there would refuse to write the thing that fixes them.
func TestScriptChangesSkipsThePreflight(t *testing.T) {
	local, _ := newGConn(t)
	d := agDialogWithPeer(t, local, nil) // any peer read would nil-panic
	d.peerFor = func(context.Context, string) (*db.ServerConn, error) {
		t.Error("Script Changes opened a peer connection")
		return nil, fmt.Errorf("unreachable")
	}

	scriptCtx, _ := gosmo.WithScript(context.Background())
	if err := d.preflightReplicas(scriptCtx, agTestRequest(t, d)); err != nil {
		t.Errorf("the preflight ran under Script Changes: %v", err)
	}
}
