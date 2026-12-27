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
		{ID: connectBtnProfile, Label: "Profile...", Enabled: historyEnabled, Run: d.profileSelectedHistory},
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
	d.startConnect(d.connectOptions())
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
