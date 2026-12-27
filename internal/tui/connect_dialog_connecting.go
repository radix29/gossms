package tui

// The Connect dialog's connection attempt, spinner and cancellation.

import (
	"cmp"
	"context"
	"time"

	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/tuikit/widgets"
)

// connectSpinner is the busy indicator (Braille: one cell wide, so the
// label after it never moves).
var connectSpinner = widgets.SpinnerBraille

// startConnect enters the connecting state and dials. The dialog closes on
// success; on failure it returns to normal with fields as typed.
func (d *ConnectDialog) startConnect(opts config.Connection) {
	d.stopConnecting()
	attempt := make(chan struct{})
	// Background is deliberate: this dial produces the first ServerConn, so
	// ARCHITECTURE.md § Threading model's "derive from sc.Server.Context()"
	// cannot apply. Cancel/Escape abort through this cancel func; quitting
	// mid-dial leaves it running but Run returns straight into exit.
	ctx, cancel := context.WithCancel(context.Background())
	d.connecting = true
	d.connectStarted = time.Now()
	d.connectAttempt = attempt
	d.connectCancel = cancel
	d.connectLabel = "Connecting..."
	// Cancel is the only live control from here, so focus is moved onto it.
	d.ButtonGroup().SetFocusedID(connectBtnCancel)

	d.app.animateUntil("animating the connect dialog spinner", connectSpinner.Period, attempt)

	phase := func(label string) {
		if d.connectAttempt == attempt {
			d.connectLabel = label
		}
	}
	done := func(err error) bool {
		if d.connectAttempt != attempt {
			// Cancelled, or superseded by a later attempt — this one no
			// longer owns the dialog, and connectServer winds it back.
			return false
		}
		d.stopConnecting()
		if err == nil {
			// The [NEW] row is now a saved connection, its name with it.
			d.isNew = false
			d.Hide()
			return true
		}
		// Back onto Connect: startConnect moved focus to Cancel, and leaving it
		// would let the Enter dismissing the error alert close the dialog.
		d.ButtonGroup().SetFocusedID(connectBtnConnect)
		d.newAttemptFailed(opts)
		return true
	}
	if d.forPeer {
		d.app.registerPeer(ctx, opts, phase, done, d.peerThen)
		return
	}
	if qp := d.target; qp != nil {
		then := d.targetThen
		d.app.dialQueryPanel(ctx, qp, opts, cmp.Or(opts.Profile, d.app.profileOf(opts)), phase, done, func() {
			d.app.rememberConnection(opts)
			if then != nil {
				then()
			}
		})
		return
	}
	d.app.connectServer(ctx, opts, phase, done)
}

// stopConnecting leaves the connecting state, stopping the spinner and
// aborting any attempt in flight. Idempotent; after a finished attempt the
// cancel is a no-op.
func (d *ConnectDialog) stopConnecting() {
	if d.connectAttempt != nil {
		close(d.connectAttempt)
		d.connectAttempt = nil
	}
	if d.connectCancel != nil {
		d.connectCancel()
		d.connectCancel = nil
	}
	d.connecting = false
}
