package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/radix29/gossms/internal/config"
)

// EmergencySave writes the text of every query panel with unsaved changes to
// config.RecoveredDir, and returns the files it wrote plus one error per panel it
// could not save. cmd/gossms's run calls it from its recover, after App.Run has
// restored the terminal: a panic on the UI goroutine ends the process, and without
// this it takes every unsaved query with it.
//
// Resuming the event loop after the panic is rejected: the state the panic left
// mid-mutation is worse than a clean exit with the text saved.
//
// Safe on a nil App and on one whose UI was never built (a panic during startup).
// It draws nothing and touches no connection: it runs after screen.Fini, with
// state the panic may have left half-updated.
func (a *App) EmergencySave() (paths []string, errs []error) {
	if a == nil || a.panels == nil {
		return nil, nil
	}
	dir, err := config.RecoveredDir()
	if err != nil {
		return nil, []error{fmt.Errorf("recovered-query directory: %w", err)}
	}
	return a.emergencySaveTo(dir, time.Now())
}

// SaveOnSignal is the SIGHUP/SIGTERM counterpart of EmergencySave: closing the
// terminal window, a dropped ssh session or a kill would otherwise end the process
// with the default action and take every unsaved query with it. tcell registers
// only SIGWINCH, so cmd/gossms's main relays the signal here.
//
// The save runs on the UI goroutine, which owns the panels, and that callback then
// quits so Run returns. If the loop has not answered within wait — it may be the
// thing that is stuck — the save runs here instead: a racy read of the panel text
// beats losing it. It runs once either way, so a loop that wakes up late only
// quits. The caller still has to exit if Run never returns.
//
// Everything goes to the log and nothing to the terminal, which after a SIGHUP is
// gone.
func (a *App) SaveOnSignal(sig os.Signal, wait time.Duration) (paths []string, errs []error) {
	return a.saveOnSignal(sig, wait, a.EmergencySave)
}

// saveOnSignal is SaveOnSignal with the save injected, so a test can aim it at
// a temporary directory.
func (a *App) saveOnSignal(sig os.Signal, wait time.Duration, save func() ([]string, []error)) (paths []string, errs []error) {
	log.Printf("received %v: saving unsaved queries and quitting", sig)
	var once sync.Once
	saveOnce := func() { once.Do(func() { paths, errs = save() }) }
	done := make(chan struct{})
	a.postAndWake(func() {
		saveOnce()
		close(done)
		a.quit()
	})
	select {
	case <-done:
	case <-time.After(wait):
		log.Printf("event loop did not answer %v within %v; saving from the signal goroutine", sig, wait)
		saveOnce()
	}
	for _, path := range paths {
		log.Printf("unsaved query recovered to %s", config.OnDiskPath(path))
	}
	for _, err := range errs {
		log.Printf("unsaved query not recovered: %v", err)
	}
	return paths, errs
}

// emergencySaveTo is EmergencySave writing into dir, stamped with now.
//
// Each panel is saved under its own recover: the panic that brought us here
// may have left one panel's editor inconsistent, and that must not cost the
// others theirs.
func (a *App) emergencySaveTo(dir string, now time.Time) (paths []string, errs []error) {
	stamp := now.Format("20060102-150405")
	for i := range a.panels.Count() {
		qp, ok := a.panels.PanelAt(i).(*QueryPanel)
		if !ok {
			continue
		}
		path, err := saveRecoveredPanel(dir, stamp, qp)
		switch {
		case err != nil:
			errs = append(errs, err)
		case path != "":
			paths = append(paths, path)
		}
	}
	return paths, errs
}

// saveRecoveredPanel writes one panel's text if it is dirty, returning "" when
// there was nothing to save.
func saveRecoveredPanel(dir, stamp string, qp *QueryPanel) (path string, err error) {
	title := "query"
	defer func() {
		if r := recover(); r != nil {
			path, err = "", fmt.Errorf("%s: panicked while saving: %v", title, r)
		}
	}()
	title = qp.Title()
	if !qp.Dirty() {
		return "", nil
	}
	text := qp.editor.Text()
	// The language's extension, not always .sql: a recovered plan.xml reopened as
	// T-SQL would have its tabs expanded.
	ext := qp.lang.Ext()
	base := stamp + "-" + recoveredFileStem(title, ext)
	// O_EXCL with a counter, never an overwrite: two panels can share a title
	// (the same file opened twice, or two files named alike in different
	// directories), and an earlier crash's files must survive a later one.
	for n := 1; ; n++ {
		name := base + ext
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		path = filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) && n < 1000 {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w", title, err)
		}
		_, werr := f.WriteString(text)
		serr := f.Sync()
		cerr := f.Close()
		if err := errors.Join(werr, serr, cerr); err != nil {
			return "", fmt.Errorf("%s: %w", title, err)
		}
		return path, nil
	}
}

// recoveredStemMax is how many bytes of the title a recovered file's name
// keeps. A file's name can be the longest its file system takes (255 bytes on
// most), which the stamp, the counter and the extension would pass.
const recoveredStemMax = 120

// recoveredFileStem makes a tab title safe as a file name on every platform:
// anything other than a letter, a digit, '.', '-' and '_' becomes '_', and a
// trailing ext, in any case, is dropped since one is added back. A long one is
// cut to recoveredStemMax.
func recoveredFileStem(title, ext string) string {
	if n := len(title) - len(ext); n >= 0 && strings.EqualFold(title[n:], ext) {
		title = title[:n]
	}
	stem := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, title)
	if stem == "" || strings.Trim(stem, ".") == "" {
		return "query"
	}
	if len(stem) > recoveredStemMax {
		stem = strings.ToValidUTF8(stem[:recoveredStemMax], "") // whole characters
	}
	return stem
}
