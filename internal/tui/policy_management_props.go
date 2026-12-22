package tui

import (
	"context"
	"math"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// policy_management_props.go is Policy Management Properties, the settings of
// the whole feature.

func policyManagementPropPages(sc *db.ServerConn) []propPage {
	return []propPage{withRequires(pagePolicyManagementGeneral(sc), "", gate.PolicyWriteRights()...)}
}

func pagePolicyManagementGeneral(sc *db.ServerConn) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			pm := sc.Server.Policies()
			cfg, err := pm.Configuration(ctx)
			if err != nil {
				return nil, nil, err
			}
			enabled := propsheet.Check("Enabled", cfg.Enabled)
			retention := propsheet.Int("Keep history for", int64(cfg.HistoryRetentionDays), 0, math.MaxInt32, "days")
			onSuccess := propsheet.Check("Log on success", cfg.LogOnSuccess)

			rows := []propsheet.Row{propsheet.Section("Policy Management"), enabled}
			switch {
			case !policyManagementCanRun(sc.Server.Info()):
				enabled.SetReadOnly(true)
				rows = append(rows, propsheet.Note("This edition does not evaluate policies on change or on schedule, and refuses to turn this on."))
			case !gate.Allows(sc, "", gate.PolicyEnableRights()...):
				// The page is writable to a policy administrator, this setting is not.
				enabled.SetReadOnly(true)
				rows = append(rows, propsheet.Note("Enabled cannot be changed by this login. "+gate.RequiresText(gate.PolicyEnableRights()...)))
			}
			rows = append(rows,
				propsheet.Note("While it is off, no policy is evaluated on change or on schedule."),
				propsheet.Section("History"),
				retention,
				propsheet.Note("0 keeps it forever. Shortening it deletes the older history the next time the purge job runs."),
				onSuccess,
				propsheet.Note("Off, only failed evaluations are recorded."),
			)
			if cfg.PurgeHistoryJobID == "" {
				rows = append(rows, propsheet.Note("No SQL Server Agent job is set to purge old history, so it is kept whatever the setting."))
			}
			return propsheet.NewForm(rows...), func(ctx context.Context) error {
				var ch gosmo.PolicyConfigurationChanges
				if enabled.Dirty() {
					ch.Enabled = new(enabled.Checked())
				}
				if retention.Dirty() {
					days, err := retention.IntValue()
					if err != nil {
						return err
					}
					ch.HistoryRetentionDays = new(int(days))
				}
				if onSuccess.Dirty() {
					ch.LogOnSuccess = new(onSuccess.Checked())
				}
				return pm.SetConfiguration(ctx, ch)
			}, nil
		},
	}
}
