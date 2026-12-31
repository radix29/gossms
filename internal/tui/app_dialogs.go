package tui

import (
	"github.com/gdamore/tcell/v3"

	"github.com/radix29/gosmo"
	"github.com/radix29/tuikit/dialogs"
)

// ---------------------------------------------------------------------------
// Lazy dialog slots
// ---------------------------------------------------------------------------

// dialogOf returns a's one dialog of type T, building it with mk and
// registering it in a.modals on first use (dialogs.Lazy, which carries the
// rule: a shown but unregistered dialog is never drawn and never gets input).
// Every dialog App owns is reached through one of the accessor methods below,
// so a dialog is never built for a session that does not open it.
//
// One slot per type: two accessors may not return the same type (they would
// share one dialog). TestEveryDialogAccessorIsInEveryDialog checks that.
//
// UI goroutine only, like every dialog method; a background goroutine posts
// (postAndWake) before touching a dialog. statusHistoryDialog is the one
// exception, fed from loader goroutines through logStatus, so it is an
// ordinary App field built in buildUI.
func dialogOf[T Dialog](a *App, mk func(*App) T) T {
	return dialogs.Lazy(&a.modals, func() T { return mk(a) })
}

// setScreen makes s the screen the UI draws on and every dialog centres on and
// sizes against: a.modals hands it to each dialog as dialogOf registers it, and
// to those already registered now — and to any a test installed without
// registering (installDialog). Dialog constructors take no screen.
func (a *App) setScreen(s tcell.Screen) {
	a.screen = s
	a.wake.SetScreen(s)
	a.events.Screen = s
	a.modals.SetScreen(s)
}

// builtDialog returns a's dialog of type T if one has been built, for code
// that only asks about an open dialog (is Key Diagnostics recording?) and must
// not build one to get the answer.
func builtDialog[T Dialog](a *App) (T, bool) {
	return dialogs.Built[T](&a.modals)
}

// appless adapts a constructor that takes nothing (tuikit's own dialogs) to
// dialogOf. No dialog constructor takes the screen: registering hands it the
// one a.modals holds (setScreen).
func appless[T Dialog](mk func() T) func(*App) T {
	return func(*App) T { return mk() }
}

// newAppFileDialog is the File dialog, confirming an overwrite through
// confirmDialog.
func newAppFileDialog(a *App) *dialogs.FileDialog {
	d := dialogs.NewFileDialog()
	d.OnConfirmOverwrite = func(path string, proceed func()) {
		// gosmo.ServerPathBase, not filepath.Base: the path uses the SQL Server
		// host's separator, so filepath.Base of `C:\Backup\db.bak` on Linux is
		// the whole string.
		a.confirmDialog().ShowConfirm("Confirm Save As",
			gosmo.ServerPathBase(path)+" already exists. Overwrite it?",
			func(confirmed bool) {
				if confirmed {
					proceed()
				}
			})
	}
	return d
}

// chooseSaveFile, chooseOpenFile, chooseOpenFiles and chooseFolder ask for a path
// on this machine: the desktop's own picker, or the File dialog where none can be
// shown or Options turns it off (tuikit's FileDialog.ShowNative*). A path on the SQL Server host goes to
// ShowOpenOn/ShowSaveOn instead: no desktop picker can browse that.
//
// The desktop's picker does not block the TUI, so panels close, queries run and
// dialogs are dismissed under it. onChoose must allow for that; wanted (nil for
// always) returning false drops the choice, for a dialog that has gone.

func (a *App) chooseSaveFile(title, start string, onChoose func(path string), wanted func() bool) {
	a.pickerStarted(a.localFileDialog().ShowNativeSave(a.runner(), title, start, onChoose, wanted))
}

func (a *App) chooseOpenFile(title, start string, onChoose func(path string), wanted func() bool) {
	a.pickerStarted(a.localFileDialog().ShowNativeOpen(a.runner(), title, start, onChoose, wanted))
}

func (a *App) chooseOpenFiles(title, start string, onChoose func(paths []string)) {
	a.pickerStarted(a.localFileDialog().ShowNativeOpenMulti(a.runner(), title, start, onChoose, nil))
}

func (a *App) chooseFolder(title, start string, onChoose func(path string), wanted func() bool) {
	a.pickerStarted(a.localFileDialog().ShowNativeFolder(a.runner(), title, start, onChoose, wanted))
}

// localFileDialog is the File dialog with Options' "Always use the built-in file
// dialog" applied, read at each prompt.
func (a *App) localFileDialog() *dialogs.FileDialog {
	d := a.fileDialog()
	d.NoNative = a.cfg.BuiltInFileDialog
	return d
}

// pickerStarted says why nothing happened when a picker was already up, perhaps
// behind the terminal's window.
func (a *App) pickerStarted(ok bool) {
	if !ok {
		a.setStatus("A file window is already open: finish or cancel it first")
	}
}

// newAppProgressDialog is the progress dialog runWithProgress drives.
func newAppProgressDialog(a *App) *dialogs.ProgressDialog {
	d := dialogs.NewProgressDialog()
	d.RevealDelay = progressRevealDelay
	d.CancellingText = "Cancelling — waiting for the server to stop"
	return d
}

// newAppKeyDiagDialog is Help > Key Diagnostics; its Copy button goes through
// the app's clipboard writer like every other copy. handleKey and handleMouse
// feed it while it is visible.
func newAppKeyDiagDialog(a *App) *dialogs.KeyDiagnosticsDialog {
	return dialogs.NewKeyDiagnosticsDialog(dialogs.KeyDiagnosticsSpec{OnCopy: a.copyWithStatus})
}

// The accessors, one per dialog type, each the only handle on its dialog. A
// new one also goes in everyDialog (app_dialogs_test.go).
func (a *App) connectDialog() *ConnectDialog             { return dialogOf(a, NewConnectDialog) }
func (a *App) findDialog() *FindReplaceDialog            { return dialogOf(a, NewFindReplaceDialog) }
func (a *App) helpDialog() *HelpDialog                   { return dialogOf(a, NewHelpDialog) }
func (a *App) updateDialog() *UpdateDialog               { return dialogOf(a, NewUpdateDialog) }
func (a *App) propsDialog() *PropertiesDialog            { return dialogOf(a, NewPropertiesDialog) }
func (a *App) propDialog() *PropDialog                   { return dialogOf(a, NewPropDialog) }
func (a *App) newDatabaseDialog() *NewDatabaseDialog     { return dialogOf(a, NewNewDatabaseDialog) }
func (a *App) newLoginDialog() *NewLoginDialog           { return dialogOf(a, NewNewLoginDialog) }
func (a *App) jobStepDialog() *JobStepDialog             { return dialogOf(a, NewJobStepDialog) }
func (a *App) newJobDialog() *NewJobDialog               { return dialogOf(a, NewNewJobDialog) }
func (a *App) newScheduleDialog() *NewScheduleDialog     { return dialogOf(a, NewNewScheduleDialog) }
func (a *App) newAlertDialog() *NewAlertDialog           { return dialogOf(a, NewNewAlertDialog) }
func (a *App) newOperatorDialog() *NewOperatorDialog     { return dialogOf(a, NewNewOperatorDialog) }
func (a *App) newCredentialDialog() *NewCredentialDialog { return dialogOf(a, NewNewCredentialDialog) }
func (a *App) sendTestMailDialog() *SendTestMailDialog   { return dialogOf(a, NewSendTestMailDialog) }
func (a *App) keyDiagDialog() *dialogs.KeyDiagnosticsDialog {
	return dialogOf(a, newAppKeyDiagDialog)
}
func (a *App) generateScriptsDialog() *GenerateScriptsDialog {
	return dialogOf(a, NewGenerateScriptsDialog)
}
func (a *App) newBackupDeviceDialog() *NewBackupDeviceDialog {
	return dialogOf(a, NewNewBackupDeviceDialog)
}
func (a *App) newAuditDialog() *NewAuditDialog         { return dialogOf(a, NewNewAuditDialog) }
func (a *App) newXESessionDialog() *NewXESessionDialog { return dialogOf(a, NewNewXESessionDialog) }
func (a *App) newAuditSpecificationDialog() *NewAuditSpecificationDialog {
	return dialogOf(a, NewNewAuditSpecificationDialog)
}
func (a *App) newDBAuditSpecDialog() *NewDatabaseAuditSpecificationDialog {
	return dialogOf(a, NewNewDatabaseAuditSpecificationDialog)
}
func (a *App) newDBScopedCredDialog() *NewDatabaseScopedCredentialDialog {
	return dialogOf(a, NewNewDatabaseScopedCredentialDialog)
}
func (a *App) addLakehouseDialog() *AddLakehouseDialog { return dialogOf(a, NewAddLakehouseDialog) }
func (a *App) addExternalDataSourceDialog() *AddExternalDataSourceDialog {
	return dialogOf(a, NewAddExternalDataSourceDialog)
}
func (a *App) newIndexDialog() *NewIndexDialog           { return dialogOf(a, NewNewIndexDialog) }
func (a *App) newStatisticsDialog() *NewStatisticsDialog { return dialogOf(a, NewNewStatisticsDialog) }
func (a *App) newCMKDialog() *NewColumnMasterKeyDialog {
	return dialogOf(a, NewNewColumnMasterKeyDialog)
}
func (a *App) newCEKDialog() *NewColumnEncryptionKeyDialog {
	return dialogOf(a, NewNewColumnEncryptionKeyDialog)
}
func (a *App) newFullTextCatalogDialog() *NewFullTextCatalogDialog {
	return dialogOf(a, NewNewFullTextCatalogDialog)
}
func (a *App) newFullTextStoplistDialog() *NewFullTextStoplistDialog {
	return dialogOf(a, NewNewFullTextStoplistDialog)
}
func (a *App) newPolicyDialog() *NewPolicyDialog       { return dialogOf(a, NewNewPolicyDialog) }
func (a *App) importPolicyDialog() *ImportPolicyDialog { return dialogOf(a, NewImportPolicyDialog) }
func (a *App) importDataDialog() *ImportDataDialog     { return dialogOf(a, NewImportDataDialog) }
func (a *App) exportDataDialog() *ExportDataDialog     { return dialogOf(a, NewExportDataDialog) }
func (a *App) newPolicyConditionDialog() *NewPolicyConditionDialog {
	return dialogOf(a, NewNewPolicyConditionDialog)
}
func (a *App) newSearchPropListDialog() *NewSearchPropertyListDialog {
	return dialogOf(a, NewNewSearchPropertyListDialog)
}
func (a *App) newFullTextIndexDialog() *NewFullTextIndexDialog {
	return dialogOf(a, NewNewFullTextIndexDialog)
}
func (a *App) agAddDatabaseDialog() *AGAddDatabaseDialog { return dialogOf(a, NewAGAddDatabaseDialog) }
func (a *App) agAddListenerDialog() *AGAddListenerDialog { return dialogOf(a, NewAGAddListenerDialog) }
func (a *App) agAddReplicaDialog() *AGAddReplicaDialog   { return dialogOf(a, NewAGAddReplicaDialog) }
func (a *App) newAGDialog() *NewAGDialog                 { return dialogOf(a, NewNewAGDialog) }
func (a *App) newEndpointDialog() *NewEndpointDialog     { return dialogOf(a, NewNewEndpointDialog) }
func (a *App) newCertificateDialog() *NewCertificateDialog {
	return dialogOf(a, NewNewCertificateDialog)
}
func (a *App) newUserDialog() *NewUserDialog             { return dialogOf(a, NewNewUserDialog) }
func (a *App) newSchemaDialog() *NewSchemaDialog         { return dialogOf(a, NewNewSchemaDialog) }
func (a *App) newRoleDialog() *NewRoleDialog             { return dialogOf(a, NewNewRoleDialog) }
func (a *App) newServerRoleDialog() *NewServerRoleDialog { return dialogOf(a, NewNewServerRoleDialog) }
func (a *App) newApplicationRoleDialog() *NewApplicationRoleDialog {
	return dialogOf(a, NewNewApplicationRoleDialog)
}
func (a *App) newSequenceDialog() *NewSequenceDialog { return dialogOf(a, NewNewSequenceDialog) }
func (a *App) newSynonymDialog() *NewSynonymDialog   { return dialogOf(a, NewNewSynonymDialog) }
func (a *App) newAsymmetricKeyDialog() *NewAsymmetricKeyDialog {
	return dialogOf(a, NewNewAsymmetricKeyDialog)
}
func (a *App) newSymmetricKeyDialog() *NewSymmetricKeyDialog {
	return dialogOf(a, NewNewSymmetricKeyDialog)
}
func (a *App) backupCertificateDialog() *BackupCertificateDialog {
	return dialogOf(a, NewBackupCertificateDialog)
}
func (a *App) createSSISCatalogDialog() *CreateSSISCatalogDialog {
	return dialogOf(a, NewCreateSSISCatalogDialog)
}
func (a *App) newSSISObjectDialog() *NewSSISObjectDialog {
	return dialogOf(a, NewNewSSISObjectDialog)
}
func (a *App) ssisVersionsDialog() *SSISVersionsDialog { return dialogOf(a, NewSSISVersionsDialog) }
func (a *App) deploySSISProjectDialog() *DeploySSISProjectDialog {
	return dialogOf(a, NewDeploySSISProjectDialog)
}
func (a *App) ssisPackagesDialog() *SSISPackagesDialog { return dialogOf(a, NewSSISPackagesDialog) }
func (a *App) executeSSISDialog() *ExecuteSSISDialog   { return dialogOf(a, NewExecuteSSISDialog) }
func (a *App) validateSSISDialog() *ValidateSSISDialog { return dialogOf(a, NewValidateSSISDialog) }
func (a *App) backupMasterKeyDialog() *BackupMasterKeyDialog {
	return dialogOf(a, NewBackupMasterKeyDialog)
}
func (a *App) regenerateMasterKeyDialog() *RegenerateMasterKeyDialog {
	return dialogOf(a, NewRegenerateMasterKeyDialog)
}
func (a *App) detachDatabaseDialog() *DetachDatabaseDialog {
	return dialogOf(a, NewDetachDatabaseDialog)
}
func (a *App) shrinkDatabaseDialog() *ShrinkDatabaseDialog {
	return dialogOf(a, NewShrinkDatabaseDialog)
}
func (a *App) shrinkFilesDialog() *ShrinkFilesDialog { return dialogOf(a, NewShrinkFilesDialog) }
func (a *App) attachDatabaseDialog() *AttachDatabaseDialog {
	return dialogOf(a, NewAttachDatabaseDialog)
}
func (a *App) newSnapshotDialog() *NewSnapshotDialog   { return dialogOf(a, NewNewSnapshotDialog) }
func (a *App) fileDialog() *dialogs.FileDialog         { return dialogOf(a, newAppFileDialog) }
func (a *App) queryListDialog() *QueryListDialog       { return dialogOf(a, NewQueryListDialog) }
func (a *App) objectSearchDialog() *ObjectSearchDialog { return dialogOf(a, NewObjectSearchDialog) }
func (a *App) optionsDialog() *OptionsDialog           { return dialogOf(a, NewOptionsDialog) }
func (a *App) filterDialog() *FilterDialog             { return dialogOf(a, NewFilterDialog) }
func (a *App) logSearchDialog() *LogSearchDialog       { return dialogOf(a, NewLogSearchDialog) }
func (a *App) promptDialog() *dialogs.PromptDialog {
	return dialogOf(a, appless(dialogs.NewPromptDialog))
}
func (a *App) profileDialog() *ProfileDialog { return dialogOf(a, appless(NewProfileDialog)) }
func (a *App) tasksDialog() *TasksDialog     { return dialogOf(a, NewTasksDialog) }
func (a *App) confirmDialog() *dialogs.ConfirmDialog {
	return dialogOf(a, appless(dialogs.NewConfirmDialog))
}
func (a *App) confirmTypedDialog() *dialogs.TypedConfirmDialog {
	return dialogOf(a, appless(dialogs.NewTypedConfirmDialog))
}
func (a *App) alertDialog() *dialogs.AlertDialog {
	return dialogOf(a, appless(dialogs.NewAlertDialog))
}
func (a *App) progressDialog() *dialogs.ProgressDialog { return dialogOf(a, newAppProgressDialog) }
func (a *App) deviceCodeDialog() *DeviceCodeDialog     { return dialogOf(a, NewDeviceCodeDialog) }
func (a *App) backupDialog() *BackupDialog             { return dialogOf(a, NewBackupDialog) }
func (a *App) restoreDialog() *RestoreDialog           { return dialogOf(a, NewRestoreDialog) }
func (a *App) valueTreeDialog() *valueTreeDialog       { return dialogOf(a, newValueTreeDialog) }
