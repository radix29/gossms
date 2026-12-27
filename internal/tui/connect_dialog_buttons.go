package tui

import (
	"fmt"
	"strings"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/widgets"
)

func (d *ConnectDialog) setButtons() {
	historyEnabled := func() bool { return !d.connecting && d.history.Selected() >= 0 }
	group := widgets.NewButtonGroup([]widgets.ButtonAction{
		{ID: connectBtnDelete, Label: "Delete", Enabled: func() bool { return historyEnabled() && !d.newRow(d.history.Selected()) },
			Run: d.deleteSelectedHistory},
		// On [NEW], once there is a server to name: the connection it saves.
		{ID: connectBtnProfile, Label: "Profile...", Run: d.profileSelectedHistory, Enabled: func() bool {
			return historyEnabled() && !(d.newRow(d.history.Selected()) && strings.TrimSpace(d.fServer.Value()) == "")
		}},
		{ID: connectBtnNew, Label: "New", Enabled: func() bool { return !d.connecting }, Run: d.startNew},
		{ID: connectBtnConnect, Label: "Connect", Enabled: func() bool { return !d.connecting && d.canConnect() },
			Run: d.connectFromForm, OnDisabledPress: func() {
				if !d.connecting {
					d.app.setStatus("Enter a server name to connect")
				}
			}},
		{ID: connectBtnCancel, Label: "Cancel", Run: d.Hide},
	})
	options := dialogs.ModalButtonOptions(connectBtnConnect, d.Hide, d.moveFocus)
	options.Alignment, options.LeftCount = widgets.ButtonAlignSplit, 2
	group.SetOptions(options)
	d.SetButtonGroup(group)
}

func (d *ConnectDialog) connectFromForm() {
	if _, _, ok := d.serverParts(); !ok {
		d.app.alertDialog().ShowAlert("Connect",
			fmt.Sprintf("The port in %q must be a number from 1 to 65535",
				strings.TrimSpace(d.fServer.Value())))
		return
	}
	opts := d.connectOptions()
	if d.isNew && opts.Profile != "" {
		if err := d.newProfileClash(opts.Profile, opts.GeneratedName()); err != nil {
			d.app.alertDialog().ShowAlert("Connect", err.Error())
			return
		}
	}
	d.startConnect(opts)
}

// newProfileClash refuses the name Profile... gave a new connection when a
// saved one has it, or when the connection (key, "" while not yet known) is
// already saved under another name: saving would rename that profile, the
// overwrite New is there to avoid.
func (d *ConnectDialog) newProfileClash(name, key string) error {
	for _, e := range d.app.cfg.Connections {
		saved := key != "" && (e.Name == key || e.GeneratedName() == key)
		switch {
		case e.Profile == "":
		case strings.EqualFold(e.Profile, name) && !saved:
			return fmt.Errorf("the profile name %q is already used by %s", e.Profile, e.GeneratedName())
		case saved && !strings.EqualFold(e.Profile, name):
			return fmt.Errorf("%s is already saved as the profile %q: choose that row to use it", key, e.Profile)
		}
	}
	return nil
}

// connectOptions is what Connect dials and, on success, saves: the form, plus
// in New the profile name Profile... gave it (AddOrUpdate keeps it).
func (d *ConnectDialog) connectOptions() config.Connection {
	opts := d.currentOptions()
	if d.isNew && d.newProfile != "" {
		opts.Profile, opts.MaxAllow = d.newProfile, d.newAllow
	}
	return opts
}
