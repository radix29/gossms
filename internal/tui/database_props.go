package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// unknownOwnerItem is the stand-in every Owner dropdown shows when the owning
// principal doesn't resolve — SUSER_SNAME/DPRINCIPAL name comes back NULL (gosmo
// reports "") for a database restored from elsewhere, a job or schedule whose
// owner_sid no longer exists, or a role or schema owned by a dropped principal.
// Without it, indexOf's 0-fallback silently displays an unrelated real login as
// the owner.
//
// Shared by database, job, schedule, role, server-role and schema properties via
// propsheet.SelectPreserving, so the six pages say the same thing about the same condition.
const unknownOwnerItem = "(unresolved owner)"

// unsetItem is the stand-in for a non-owner setting the server reports blank
// — a login with no default database or language, a user with no default
// schema (normal for one mapped to a Windows group). Distinct from
// unknownOwnerItem because "nothing is configured" and "the configured
// principal has vanished" are different facts, and the second is the one
// worth chasing.
const unsetItem = "(not set)"

// databasePropPages builds the page set for Database Properties. General
// is mostly a read-only info page, aside from Owner/Recovery model; every
// other page is fully or partially editable — Files/Filegroups support
// rename/resize/growth/max size and Add/Remove, Database Scoped
// Configurations covers the well-known options with a read-only dump of
// the rest, and Query Store exposes its full configuration plus
// Flush/Clear actions. On an Azure engine edition a read-only Resource
// Governance page follows them. Fabric DW omits unsupported pages.
func databasePropPages(sc *db.ServerConn, dbName string) []propPage {
	w := gate.DatabaseWriteRights()
	// Fabric DW has no files, filegroups, change tracking, Query Store, extended
	// properties, scoped configurations or resource governance to show: its list
	// is the supported subset, in the same order, built rather than filtered by title.
	if !explorerSupport(sc).has(oeFullDatabaseProperties) {
		return []propPage{
			withRequires(pageDatabaseGeneral(sc, dbName), dbName, w...),
			withRequires(pageDatabaseOptions(sc, dbName), dbName, w...),
			withRequires(pageDatabasePermissions(sc, dbName), dbName, gate.ControlDB, gate.AlterAnyDatabase),
		}
	}
	pages := []propPage{
		withRequires(pageDatabaseGeneral(sc, dbName), dbName, w...),
		withRequires(pageDatabaseFiles(sc, dbName), dbName, w...),
		withRequires(pageDatabaseFilegroups(sc, dbName), dbName, w...),
		withRequires(pageDatabaseOptions(sc, dbName), dbName, w...),
		withRequires(pageDatabaseChangeTracking(sc, dbName), dbName, w...),
		withRequires(pageDatabaseQueryStore(sc, dbName), dbName, w...),
		withRequires(pageDatabasePermissions(sc, dbName), dbName, gate.ControlDB, gate.AlterAnyDatabase),
		withRequires(pageDatabaseExtendedProperties(sc, dbName), dbName, w...),
		withRequires(pageDatabaseScopedConfig(sc, dbName), dbName, w...),
	}
	// Resource Governance last, and only on an Azure edition: the two views
	// it reads exist nowhere else. Appended rather than inserted so the page
	// order every other edition sees is untouched — nothing indexes this
	// slice, the dialog addresses pages by title.
	if serverIsAzure(sc) {
		pages = append(pages, pageDatabaseResourceGovernance(sc, dbName))
	}
	return pages
}

// unavailableValue fills a property Fabric DW cannot report, as the Fabric
// statistics page does.
const unavailableValue = "n/a"

// fabricPropertyUnavailable reports whether err from an optional metadata read
// (space, row counts, partitions, backup history) means Fabric DW simply lacks
// it, so the page shows unavailableValue there and loads the rest. Off Fabric,
// and for cancellation, timeouts and transient failures, the load still fails
// rather than reporting missing data.
func fabricPropertyUnavailable(ctx context.Context, sc *db.ServerConn, err error) bool {
	return err != nil && sc.IsFabricDW() && ctx.Err() == nil && sc.Server.Context().Err() == nil &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) &&
		!gosmo.IsTransient(err)
}

func pageDatabaseGeneral(sc *db.ServerConn, dbName string) propPage {
	return propPage{
		title:     "General",
		givesAway: true,
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			d, err := sc.Server.DatabaseByName(ctx, dbName)
			if err != nil {
				return nil, nil, err
			}
			if d.State == gosmo.DatabaseOnline {
				// Collation is empty for one AUTO_CLOSE had closed; a refused
				// read leaves the row empty, as before.
				_, _ = d.ReadCollation(ctx)
			}
			space, err := d.SpaceUsed(ctx)
			if err != nil && !fabricPropertyUnavailable(ctx, sc, err) {
				return nil, nil, err
			}
			sizeMB, availableMB := unavailableValue, unavailableValue
			if err == nil {
				sizeMB = fmt.Sprintf("%.2f", space.TotalMB)
				availableMB = fmt.Sprintf("%.2f", space.UnallocatedMB)
			}
			opts, err := d.Options(ctx)
			if err != nil {
				return nil, nil, err
			}
			users, err := d.Users(ctx)
			if err != nil {
				return nil, nil, err
			}
			history, historyErr := sc.Server.BackupHistory(ctx, dbName)
			if historyErr != nil && !fabricPropertyUnavailable(ctx, sc, historyErr) {
				return nil, nil, historyErr
			}
			logins, err := sc.Server.Logins(ctx)
			if err != nil {
				return nil, nil, err
			}
			loginNames := slicex.Map(logins, func(l *gosmo.Login) string { return l.Name })
			slices.Sort(loginNames)
			lastFull, lastDiff, lastLog := "Never", "Never", "Never"
			if historyErr != nil {
				lastFull, lastDiff, lastLog = unavailableValue, unavailableValue, unavailableValue
			}
			for _, b := range history {
				switch b.SetType {
				case gosmo.BackupSetDatabase:
					if lastFull == "Never" {
						lastFull = formatSQLDate(b.BackupFinish)
					}
				case gosmo.BackupSetDifferential:
					if lastDiff == "Never" {
						lastDiff = formatSQLDate(b.BackupFinish)
					}
				case gosmo.BackupSetLog:
					if lastLog == "Never" {
						lastLog = formatSQLDate(b.BackupFinish)
					}
				}
			}

			// sys.database_principals is metadata-visibility filtered, so a
			// login without VIEW DEFINITION counts only the users it can see
			// and the page would state that smaller number as fact — 5 of
			// HealthClinic's 8, measured on both test servers.
			dbCaps := sc.DatabaseCapabilities(ctx, dbName)
			userCount := valueOrUnreadable(dbCaps, "VIEW DEFINITION", strconv.Itoa(len(users)))

			ownerRow := propsheet.SelectPreserving("Owner", loginNames, opts.Owner, unknownOwnerItem)
			recoveryItems := []string{"SIMPLE", "FULL", "BULK_LOGGED"}
			recoveryRow := propsheet.Select("Recovery model", recoveryItems, indexOf(recoveryItems, string(d.RecoveryModel)))
			// An Azure edition owns its own backup chain and answers any
			// ALTER DATABASE ... SET RECOVERY with Msg 5008 — a user database
			// there is FULL and stays FULL. Read-only rather than absent, so
			// the model is still shown; Dirty() then never fires, and apply
			// below cannot emit the statement.
			var recoveryNote []propsheet.Row
			if serverIsAzure(sc) {
				recoveryRow.SetReadOnly(true)
				recoveryNote = []propsheet.Row{propsheet.Note("Recovery model is fixed on " +
					sc.Server.Info().EngineEdition.String() + ".")}
			}

			rows := []propsheet.Row{
				propsheet.Section("Database information"),
				propsheet.Static("Name", d.Name),
				propsheet.Static("Status", string(d.State)),
				ownerRow,
				propsheet.Static("Date created", formatSQLDate(d.CreateDate)),
				propsheet.Static("Size (MB)", sizeMB),
				propsheet.Static("Space available (MB)", availableMB),
				propsheet.Static("Number of users", userCount),
				propsheet.Section("Maintenance"),
				propsheet.Static("Collation", d.Collation),
				propsheet.Static("Compatibility level", strconv.Itoa(int(d.CompatibilityLevel))),
				recoveryRow,
			}
			rows = append(rows, recoveryNote...)
			rows = append(rows,
				propsheet.Static("Page verify", opts.PageVerify),
				propsheet.Static("Auto close", boolStr(opts.AutoClose)),
				propsheet.Static("Auto shrink", boolStr(opts.AutoShrink)),
				propsheet.Static("Last database backup", lastFull),
				propsheet.Static("Last differential backup", lastDiff),
				propsheet.Static("Last log backup", lastLog),
				propsheet.Section("Containment"),
				propsheet.Static("Containment type", opts.Containment),
				propsheet.Static("Encrypted", boolStr(opts.IsEncrypted)),
				propsheet.Static("Trustworthy", boolStr(opts.IsTrustworthy)),
				propsheet.Static("Read only", boolStr(d.IsReadOnly)),
			)
			f := propsheet.NewForm(rows...)

			apply := func(ctx context.Context) error {
				d, err := sc.Server.DatabaseByName(ctx, dbName)
				if err != nil {
					return err
				}
				if recoveryRow.Dirty() {
					model := gosmo.RecoveryModel(recoveryItems[recoveryRow.Selected()])
					if err := d.SetRecoveryModel(ctx, model); err != nil {
						return err
					}
				}
				// Last: the login may not alter the database once it is another's.
				if owner, ok := ownerRow.ChangedTo(); ok {
					return d.SetOwner(ctx, owner)
				}
				return nil
			}
			return f, apply, nil
		},
	}
}
