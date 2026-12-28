package tui

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
	"github.com/radix29/tuikit/widgets"
)

// buildFileSpec builds a gosmo.DatabaseFileSpec from a Data/Log file section's
// four rows, or nil if all were left blank: the server's bare CREATE DATABASE
// default for that file (one file at the default path/size). A blank field when
// a sibling is set falls back to defaultName and defaultDir/name+ext, the
// identity SQL Server would have chosen. With defaultDir unknown (the server
// reports no default path) Path stays empty: gosmo places the file from its own
// connect-time copy of the default, or refuses before sending. A bare file name
// would reach the server, which takes it as relative and fails (Msg 5105).
func buildFileSpec(nameRow, pathRow *propsheet.TextRow, sizeRow, growthRow *propsheet.TextRow, defaultName, defaultDir, ext string) *gosmo.DatabaseFileSpec {
	name := strings.TrimSpace(nameRow.Value())
	path := strings.TrimSpace(pathRow.Value())
	sizeMB, _ := sizeRow.IntValue()
	growthMB, _ := growthRow.IntValue()
	if name == "" && path == "" && sizeMB == 0 && growthMB == 0 {
		return nil
	}
	name = cmp.Or(name, defaultName)
	if path == "" && defaultDir != "" {
		path = gosmo.JoinServerPath(defaultDir, name+ext)
	}
	return &gosmo.DatabaseFileSpec{Name: name, Path: path, SizeKB: sizeMB * 1024, GrowthKB: growthMB * 1024}
}

// buildNewDatabaseGeneralPage builds the General page: identity (name, owner,
// collation), maintenance (recovery model, compatibility level, seeded from
// model as a bare CREATE DATABASE inherits), and the initial data/log file. It
// returns the Name field alongside form/apply so the dialog can read it back for
// the Options/Filegroups pages' dbName lookups and the uniqueness preflight, and
// the owner change as an apply of its own: a login with CREATE ANY DATABASE alone
// may not set options or add filegroups once the database is another's (Msg 5011,
// 916), so the dialog runs it after those pages.
func buildNewDatabaseGeneralPage(sc *db.ServerConn, pf *ndbPrefetch) (form *propsheet.Form, create, setOwner propApply, name *propsheet.TextRow, collationName func() string) {
	nameField := propsheet.Text("Database name", "", 30)
	ownerRow := propsheet.Select("Owner", pf.loginNames, indexOf(pf.loginNames, pf.defaultOwner))
	collationField := propsheet.Text("Collation", "", 30)

	recoveryItems := []string{"SIMPLE", "FULL", "BULK_LOGGED"}
	recoveryRow := propsheet.Select("Recovery model", recoveryItems, indexOf(recoveryItems, string(pf.modelRecovery)))
	compatItems := compatItemsFor(int(pf.modelCompat), serverMajor(sc))
	compatRow := propsheet.Select("Compatibility level", compatItems, indexOf(compatItems, strconv.Itoa(int(pf.modelCompat))))

	dataNameField := propsheet.Text("Logical name", "", 24)
	dataPathField := propsheet.Text("Path", "", 40)
	dataSizeField := propsheet.Int("Initial size", 0, 0, 16777216, "MB")
	dataGrowthField := propsheet.Int("Growth", 0, 0, 2097151, "MB")

	logNameField := propsheet.Text("Logical name", "", 24)
	logPathField := propsheet.Text("Path", "", 40)
	logSizeField := propsheet.Int("Initial size", 0, 0, 16777216, "MB")
	logGrowthField := propsheet.Int("Growth", 0, 0, 2097151, "MB")

	// An Azure edition rejects the file clauses outright (Msg 41918, "Specifying
	// files and filegroups in CREATE DATABASE is not supported") and answers a
	// follow-on SET RECOVERY with Msg 5008, user databases being FULL only. CREATE
	// DATABASE works there as long as those clauses are absent, which is what a
	// blank file section emits (buildFileSpec returns nil), so the rows are made
	// read-only rather than the dialog withheld. Read-only also keeps Dirty() false
	// on the recovery row, so apply cannot emit the statement either.
	fileNote := "Leave a file's fields blank to use the server default (logical name/path derived from the database name, server-default size and growth)."
	if serverIsAzure(sc) {
		for _, r := range []*propsheet.TextRow{
			dataNameField, dataPathField, dataSizeField, dataGrowthField,
			logNameField, logPathField, logSizeField, logGrowthField,
		} {
			r.SetReadOnly(true)
		}
		recoveryRow.SetReadOnly(true)
		fileNote = sc.Server.Info().EngineEdition.String() +
			" places and sizes a database's files itself, and its user databases are FULL recovery only, so those fields cannot be set here."
	}

	f := propsheet.NewForm(
		propsheet.Section("Database identity"),
		nameField, ownerRow, collationField,
		propsheet.Section("Maintenance"),
		recoveryRow, compatRow,
		propsheet.Section("Data file"),
		dataNameField, dataPathField, dataSizeField, dataGrowthField,
		propsheet.Section("Log file"),
		logNameField, logPathField, logSizeField, logGrowthField,
		propsheet.Note(fileNote),
	)

	apply := func(ctx context.Context) error {
		name := strings.TrimSpace(nameField.Value())
		opts := &gosmo.CreateDatabaseRequest{
			Name:        name,
			Collation:   strings.TrimSpace(collationField.Value()),
			PrimaryFile: buildFileSpec(dataNameField, dataPathField, dataSizeField, dataGrowthField, name, pf.defaultDataPath, ".mdf"),
			LogFile:     buildFileSpec(logNameField, logPathField, logSizeField, logGrowthField, name+"_log", pf.defaultLogPath, ".ldf"),
		}
		// Recovery model and compatibility level are set explicitly only when the user
		// chose something other than what a bare CREATE DATABASE inherits from model,
		// as with every Dirty()-gated row here; this keeps Script Changes free of no-op
		// ALTERs.
		if recoveryRow.Dirty() {
			opts.RecoveryModel = gosmo.RecoveryModel(recoveryItems[recoveryRow.Selected()])
		}
		if compatRow.Dirty() {
			compatN, _ := strconv.Atoi(compatItems[compatRow.Selected()])
			opts.CompatLevel = gosmo.CompatibilityLevel(compatN)
		}
		_, err := sc.Server.CreateDatabase(ctx, *opts)
		return err
	}
	applyOwner := func(ctx context.Context) error {
		if !ownerRow.Dirty() {
			return nil
		}
		return sc.Server.DatabaseRef(strings.TrimSpace(nameField.Value())).SetOwner(ctx, ownerRow.Value())
	}
	// collation is the one the database will be created with: the typed one, else
	// the server's, which CREATE DATABASE without COLLATE takes.
	collation := func() string {
		if c := strings.TrimSpace(collationField.Value()); c != "" {
			return c
		}
		return serverCollation(sc)
	}
	return f, apply, applyOwner, nameField, collation
}

// buildNewDatabaseOptionsPage builds databaseOptionRows from model's current
// options rather than an existing database's. CREATE DATABASE inherits all of
// these from model, so a dirty row means the user chose something else, and
// only those need a follow-on ALTER DATABASE SET once dbName() exists.
func buildNewDatabaseOptionsPage(sc *db.ServerConn, pf *ndbPrefetch, dbName func() string) (*propsheet.Form, propApply) {
	rows, tracked, userAccessRow := databaseOptionRows(pf.modelOptions)
	f := propsheet.NewForm(rows...)

	apply := func(ctx context.Context) error {
		d := sc.Server.DatabaseRef(dbName())
		if err := applyTrackedOptions(ctx, d, tracked, gosmo.TerminationNone); err != nil {
			return err
		}
		if err := applyRestrictAccess(ctx, d, userAccessRow); err != nil {
			return err
		}
		return nil
	}
	return f, apply
}

// buildNewDatabaseFilegroupsPage adapts pageDatabaseFilegroups' grid/Add/
// Remove/default/read-only UI: seeded empty, so every entry is a pending add,
// plus an inline "optional first file" mini-form under the Add-filegroup fields.
func buildNewDatabaseFilegroupsPage(sc *db.ServerConn, pf *ndbPrefetch, dbName, collation func() string) (*propsheet.Form, propApply) {
	type fgEdit struct {
		propsheet.PendingState
		name         string
		isDefault    bool
		isReadOnly   bool
		fileName     string // "" = no first file
		filePath     string
		fileSizeKB   int64
		fileGrowthKB int64
	}
	// Names compare under the General page's collation as it says at each Add,
	// not as it said when the page was built: newPendingEdits fixes one.
	edits := propsheet.NewPendingEdits(nil,
		func(a, b string) bool { return gosmo.SameName(collation(), a, b) },
		func(e *fgEdit) string { return e.name }, nil, nil)

	// Same Msg 41918 as the General page's file rows: an Azure edition takes no
	// filegroup clause in CREATE DATABASE and nothing on this page is not one. The
	// page stays in the list (dropping it would renumber the dialog's fixed
	// pages/forms/applyFns triple) and says why.
	if serverIsAzure(sc) {
		f := propsheet.NewForm(
			propsheet.Note(sc.Server.Info().EngineEdition.String() +
				" does not accept filegroups in CREATE DATABASE (Msg 41918). A database created here gets the server's own PRIMARY filegroup."),
		)
		return f, func(context.Context) error { return nil }
	}

	rowsFor := func() ([][]string, [][]bool) {
		text := make([][]string, len(edits.All()))
		values := make([][]bool, len(edits.All()))
		for i, e := range edits.All() {
			fileCount := "0"
			if e.fileName != "" {
				fileCount = "1"
			}
			text[i] = []string{e.name, fileCount}
			values[i] = []bool{e.isReadOnly, e.isDefault}
		}
		return text, values
	}
	fgRow := propsheet.NewToggleGrid([]string{"Name", "Files", "Read-only", "Default"}, []int{2, 3}, 8)
	syncToggles := func() {
		rows := edits.All()
		for i, v := range fgRow.Values() {
			if i < len(rows) {
				rows[i].isReadOnly, rows[i].isDefault = v[0], v[1]
			}
		}
	}

	nameField := propsheet.Text("New filegroup name", "", 24)
	nameField.SetValidate(propsheet.NotAdded("filegroup", "Add"))
	fileNameField := propsheet.Text("First file logical name", "", 24)
	filePathField := propsheet.Text("First file path", "", 40)
	fileSizeField := propsheet.Int("First file initial size", 0, 0, 16777216, "MB")
	fileGrowthField := propsheet.Int("First file growth", 0, 0, 2097151, "MB")
	refuseUnadded("Add", fileNameField, filePathField, fileSizeField, fileGrowthField)

	hint := propsheet.Hint()
	var addBtn, removeBtn *widgets.Button
	addBtn = widgets.NewButton("Add", func() {
		syncToggles()
		name := nameField.Value()
		if name == "" {
			hint.Set("Type a filegroup name first.")
			return
		}
		if i := edits.Index(name); i >= 0 {
			// Already present: say so and select it rather than leave the button looking
			// broken.
			hint.Set("A filegroup named " + name + " is already listed.")
			fgRow.Grid.SetSelectedRow(i)
			return
		}
		hint.Clear()
		sizeMB, _ := fileSizeField.IntValue()
		growthMB, _ := fileGrowthField.IntValue()
		edits.Add(&fgEdit{
			name:         name,
			fileName:     strings.TrimSpace(fileNameField.Value()),
			filePath:     strings.TrimSpace(filePathField.Value()),
			fileSizeKB:   sizeMB * 1024,
			fileGrowthKB: growthMB * 1024,
		})
		text, values := rowsFor()
		fgRow.SetRows(text, values)
		nameField.SetValue("")
		fileNameField.SetValue("")
		filePathField.SetValue("")
		fileSizeField.SetValue("0")
		fileGrowthField.SetValue("0")
	})
	removeBtn = widgets.NewButton("Remove", func() {
		syncToggles()
		rows := edits.All()
		row := fgRow.Grid.SelectedRow()
		if row < 0 || row >= len(rows) {
			hint.Set("Select a filegroup in the grid above to remove it.")
			return
		}
		hint.Clear()
		edits.Remove(rows[row])
		text, values := rowsFor()
		fgRow.SetRows(text, values)
	})

	fgRow.DirtyFn = func() bool {
		syncToggles()
		return edits.Dirty()
	}
	fgRow.RevertFn = func() {
		edits.Revert()
		text, values := rowsFor()
		fgRow.SetRows(text, values)
	}
	// A filegroup without a first file is created empty, where Read-only and
	// Default are Msg 5050 — after the database exists (review plan M3).
	fgRow.ValidateFn = func() error {
		syncToggles()
		for _, e := range edits.All() {
			if e.fileName == "" && (e.isReadOnly || e.isDefault) {
				return emptyFilegroupToggleError(e.name)
			}
			// Caught here, not by AddFile: by then the database exists.
			if e.fileName != "" && e.filePath == "" && pf.defaultDataPath == "" {
				return fmt.Errorf("filegroup %s: give its first file a path — the server reports no default data directory", e.name)
			}
		}
		return nil
	}

	f := propsheet.NewForm(
		propsheet.Section("Filegroups"),
		fgRow,
		propsheet.Section("Add filegroup"),
		nameField,
		propsheet.Section("Optional first file"),
		fileNameField, filePathField, fileSizeField, fileGrowthField,
		propsheet.Buttons(addBtn, removeBtn),
		hint,
		propsheet.Note("Only one row-data filegroup can be the default. Leave the first-file fields blank to add an empty filegroup — the database's PRIMARY filegroup and its data/log files come from the General page, not here."),
	)
	f.SetCommit(syncToggles)

	apply := func(ctx context.Context) error {
		if !edits.Dirty() {
			return nil
		}
		d := sc.Server.DatabaseRef(dbName())
		for _, e := range edits.All() {
			if err := d.AddFileGroup(ctx, e.name); err != nil {
				return err
			}
			if e.fileName != "" {
				path := e.filePath
				if path == "" {
					path = gosmo.JoinServerPath(pf.defaultDataPath, e.fileName+".ndf")
				}
				spec := gosmo.DatabaseFileSpec{
					Name: e.fileName, FileGroup: e.name, Path: path,
					SizeKB: e.fileSizeKB, GrowthKB: e.fileGrowthKB,
				}
				if err := d.AddFile(ctx, spec); err != nil {
					return err
				}
			}
			if e.isReadOnly {
				if err := d.FileGroupRef(e.name).SetReadOnly(ctx, true, gosmo.TerminationNone); err != nil {
					return err
				}
			}
			if e.isDefault {
				if err := d.FileGroupRef(e.name).SetDefault(ctx); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return f, apply
}
