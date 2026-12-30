package tui

import (
	"strings"
	"testing"

	"github.com/radix29/tuikit/propsheet"
)

// msdb cuts a longer text to its parameter's type and says nothing, so each page
// has to refuse one: a job made under a cut name is not found by the pages after.

func TestNewAgentObjectsRefuseANameMsdbWouldCut(t *testing.T) {
	long := strings.Repeat("x", 129)
	job, _ := newJobDialog(t)
	alert, _ := newAlertDialog(t)
	sched, _ := newScheduleDialog(t)
	op, _ := newOperatorDialog(t, newOperatorResponses()...)
	for noun, d := range map[string]struct {
		form      *propsheet.Form
		preflight func() error
	}{
		"job":      {job.forms[0], job.preflight},
		"alert":    {alert.forms[0], alert.preflight},
		"schedule": {sched.forms[0], sched.preflight},
		"operator": {op.forms[0], op.preflight},
	} {
		editText(t, d.form, "Name", long)
		if err := d.preflight(); err == nil || !strings.Contains(err.Error(), "at most 128") {
			t.Errorf("%s: preflight on a 129-character name = %v", noun, err)
		}
	}
}

func TestAgentTextsMsdbWouldCutAreRefused(t *testing.T) {
	job, _ := newJobDialog(t)
	alert, _ := newAlertDialog(t)
	op, _ := newOperatorDialog(t, newOperatorResponses()...)
	for _, tc := range []struct {
		form  *propsheet.Form
		label string
		most  int
	}{
		{job.forms[0], "Description", 512},
		{alert.forms[0], "Notification message", 512},
		{op.forms[0], "E-mail address", 100},
	} {
		editText(t, tc.form, tc.label, strings.Repeat("x", tc.most))
		if err := tc.form.Validate(); err != nil {
			t.Errorf("%s of %d characters refused: %v", tc.label, tc.most, err)
		}
		editText(t, tc.form, tc.label, strings.Repeat("x", tc.most+1))
		if tc.form.Validate() == nil {
			t.Errorf("%s of %d characters accepted", tc.label, tc.most+1)
		}
	}
}

// Unticking "No end date" and leaving the date blank saved a schedule with no end:
// the blank row is not dirty, so its own rule never ran.
func TestScheduleFormNeedsTheEndDateItAsksFor(t *testing.T) {
	f := newScheduleFreqForm()
	form := propsheet.NewForm(f.rows()...)
	f.noEndDateCheck.Edit(false)
	if form.Validate() == nil {
		t.Error("a blank end date was accepted")
	}
	f.endDateField.Edit("2030-01-31")
	if err := form.Validate(); err != nil {
		t.Errorf("with an end date: %v", err)
	}
	f.endDateField.Edit("")
	f.noEndDateCheck.Edit(true)
	if err := form.Validate(); err != nil {
		t.Errorf("with no end date asked for: %v", err)
	}
}

// msdb reads a start date of 0 as today, on an update too.
func TestScheduleGeneralRefusesABlankStartDate(t *testing.T) {
	_, _, form, _ := loadSchedulePage(t)
	editText(t, form, "Start date (YYYY-MM-DD)", " ")
	if form.Validate() == nil {
		t.Error("a blank start date was accepted")
	}
}

// msdb trims a step's name: read untrimmed, " a" and "a" passed as two names and
// the second was refused with the job already made.
func TestJobStepNameIsReadAsMsdbStoresIt(t *testing.T) {
	p := newJobStepPanel(defaultDatabaseItem, nil, jobStepTypes{offered: []string{tsqlSubsystem}}, 4)
	e := newJobStepEdit()
	p.write(e, []*jobStepEdit{e})
	p.nameField.Edit("  load ")
	p.read(e)
	if e.name != "load" {
		t.Errorf("name = %q, want load", e.name)
	}
	p.nameField.Edit(strings.Repeat("x", 129))
	if p.nameField.Validate() == nil {
		t.Error("a 129-character step name was accepted")
	}
}

func TestRenamingAnAgentObjectChecksAndTrimsTheName(t *testing.T) {
	sc, inst := newGConn(t, agentAlertResponses()...)
	rename := objectOps[NodeAgentAlert].rename
	n := nodeData{Type: NodeAgentAlert, Name: agentAlertName}
	if rename(t.Context(), sc, n, strings.Repeat("x", 129)) == nil {
		t.Error("a 129-character name was accepted")
	}
	if got := inst.Statements(); len(got) != 0 {
		t.Fatalf("wrote %q for a refused name", got)
	}
	if err := rename(t.Context(), sc, n, " Disk full "); err != nil {
		t.Fatal(err)
	}
	assertOneStatement(t, inst, "@new_name = N'Disk full'")
}

// A create, delete or rename changes the reports and Job Activity too, not only
// the folder it reloads.
func TestAgentFolderReloadStalesTheOtherAgentDetails(t *testing.T) {
	a := newTestApp()
	a.detailBrowser = a.newDetailBrowser()
	sc, _ := newGConn(t)
	activity := &explorerNode{data: nodeData{Type: NodeAgentJobActivity, conn: sc}}
	logins := &explorerNode{data: nodeData{Type: NodeLogins, conn: sc}}
	for _, n := range []*explorerNode{activity, logins} {
		a.detailBrowser.cache[n] = &detailResult{cols: []string{"Name"}}
	}
	a.reloadAgentFolders(sc, folderOf("", NodeAgentUserJobs))
	if _, ok := a.detailBrowser.cache[activity]; ok {
		t.Error("Job Activity stayed cached")
	}
	if _, ok := a.detailBrowser.cache[logins]; !ok {
		t.Error("Logins was dropped")
	}
}
