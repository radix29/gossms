package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/tuikit/core"
)

// loadServerDetails lists the server's folders (detail_browser_drill.go) above
// its connect-time-cached info (version, edition, paths, CPU count, physical
// memory; no round trip, since gosmo.Server.Info() returns what Connect loaded),
// both immediately, then backfills
// available memory and NUMA node count (one DMV query each), then per-volume
// disk free space, appended once it lands.
func (db *DetailBrowser) loadServerDetails(fetchCtx context.Context, app *App, sc *dbconn.ServerConn, node *explorerNode, seq int) {
	// Everything below, including the "instant" first stage, runs on a background
	// goroutine: never call postPartial/postFinal (and the wakeEventLoop they
	// trigger) directly from ShowNodeDetails' goroutine (the UI goroutine); see
	// wakeEventLoop's doc comment in app.go.
	snap := node.snapshot()
	app.safegoRepair("loading server details", db.panicRepair(node, seq), func() {
		info := sc.Server.Info()
		// The server's folders lead, as SSMS lists them; reading them costs no
		// round trip (loadServerChildren reads only Info).
		rows := append(childFolderRows(fetchCtx, sc, snap), [][]string{
			{"Server", sc.Opts.Server},
			{"Version", info.ProductVersion},
			{"Edition", info.Edition},
			{"Platform", platformText(info)},
			{"Collation", info.Collation},
			{"Data Path", info.DefaultDataPath},
			{"Log Path", info.DefaultLogPath},
			{"CPU Count", sysInfoInt(info, int64(info.LogicalCPUCount))},
			{"Memory (MB)", sysInfoMB(info)},
			{"Version String", versionBanner(info)},
			{"Available Memory (MB)", "Loading..."},
			{"NUMA Nodes", "Loading..."},
		}...)
		// The two backfilled rows are found by label, not fixed index: adding a row
		// above them would silently redirect the backfill into the wrong row.
		availMemRow := mustPropertyRowIndex(rows, "Available Memory (MB)")
		numaRow := mustPropertyRowIndex(rows, "NUMA Nodes")

		cols := propertyValueColumns
		// The worker keeps the final rows; only UI callbacks may change the
		// independent partial rows retained by the grid.
		partialRows := slicex.Map(rows, func(row []string) []string { return slices.Clone(row) })
		db.postPartial(app, seq, cols, partialRows)

		ctx, cancel := context.WithTimeout(fetchCtx, childFetchTimeout)
		defer cancel()

		if mem, err := sc.Server.MemoryStats(ctx); err == nil {
			rows[availMemRow][1] = formatMB(float64(mem.AvailableMemoryMB))
		} else {
			rows[availMemRow][1] = "N/A"
		}
		if proc, err := sc.Server.ProcessorInfo(ctx); err == nil {
			rows[numaRow][1] = strconv.Itoa(proc.NUMANodeCount)
		} else {
			rows[numaRow][1] = "N/A"
		}
		availableMemory, numaNodes := rows[availMemRow][1], rows[numaRow][1]
		app.postAndWake(func() {
			if db.run.Current(seq) {
				partialRows[availMemRow][1] = availableMemory
				partialRows[numaRow][1] = numaNodes
				db.grid.RefreshColumnWidths()
			}
		})

		// Cross-platform disk free space (sys.dm_os_volume_stats works identically on
		// Windows and Linux). Appended once it lands rather than backfilled in place,
		// since the row count is only known now.
		for _, r := range serverDiskSpaceRows(ctx, sc) {
			rows = append(rows, []string{r[0], r[1]})
		}
		db.postFinal(app, node, seq, cols, rows, nil)
	})
}

// serverDiskSpaceRows builds the label/value pairs behind the "Disk space"
// readout, shared by Object Explorer Details and Server Properties > Database
// Settings so the two can't disagree. An unreadable DMV returns no rows rather
// than an error: disk space is a garnish on both pages.
//
// On an Azure engine edition sys.dm_os_volume_stats describes the container the
// engine runs inside, not the instance (a Managed Instance reports the same C:\
// mount twice, with a total of 192 MB against 64 and 96 GB available). Those rows
// are worse than nothing, so Azure reads the instance's own quota from
// sys.server_resource_stats.
func serverDiskSpaceRows(ctx context.Context, sc *dbconn.ServerConn) [][2]string {
	if sc.Server.Info().IsAzure() {
		st, err := sc.Server.LatestServerResourceStats(ctx)
		if err != nil {
			return nil
		}
		free := float64(st.ReservedStorageMB) - st.StorageSpaceUsedMB
		return [][2]string{{"Storage", formatMB(free) + " free of " + formatMB(float64(st.ReservedStorageMB))}}
	}

	vols, err := sc.Server.DiskVolumes(ctx)
	if err != nil {
		return nil
	}
	var out [][2]string
	for i, v := range usableDiskVolumes(vols) {
		out = append(out, [2]string{diskVolumeLabel(i, v), diskVolumeValue(v)})
	}
	return out
}

// usableDiskVolumes drops the volume rows that would render as nonsense and
// collapses repeats of one volume.
//
// sys.dm_os_volume_stats is read once per database file and grouped by mount point
// *and* byte counts, so a host answering with a different available_bytes per file
// (an Azure Managed Instance does, twice for C:\) yields several rows for one
// volume. A total of zero, or an available figure larger than the total, is the
// host reporting a volume it does not own (gosmo's DiskVolumeInfo.Plausible,
// shared with the CLI's FileVolumes rows).
func usableDiskVolumes(vols []gosmo.DiskVolumeInfo) []gosmo.DiskVolumeInfo {
	seen := make(map[string]bool, len(vols))
	out := make([]gosmo.DiskVolumeInfo, 0, len(vols))
	for _, v := range vols {
		if !v.Plausible() {
			continue
		}
		// A volume the host names neither way can't be deduped — the sample
		// path is per-file, not per-volume — so it is kept as it comes.
		key := v.MountPoint + "\x00" + v.VolumeName
		if key != "\x00" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, v)
	}
	return out
}

// diskVolumeLabel names a disk volume row: the mount point/drive letter
// when SQL Server reports one, else the OS volume label, else a numbered
// fallback (some containerized Linux hosts report both blank).
func diskVolumeLabel(i int, v gosmo.DiskVolumeInfo) string {
	switch {
	case v.MountPoint != "":
		return "Disk (" + v.MountPoint + ")"
	case v.VolumeName != "":
		return "Disk (" + v.VolumeName + ")"
	default:
		return fmt.Sprintf("Disk %d", i+1)
	}
}

// diskVolumeValue formats a disk volume's free/total space, appending a
// sample database file path when the volume itself couldn't be named.
func diskVolumeValue(v gosmo.DiskVolumeInfo) string {
	val := formatMB(v.AvailableMB) + " free of " + formatMB(v.TotalMB)
	if v.MountPoint == "" && v.VolumeName == "" && v.SamplePath != "" {
		val += " (" + v.SamplePath + ")"
	}
	return val
}

// errorLogFilesDetail builds the SQL Server Logs / Agent Error Logs folder's
// detail view: one row per log file, matching what the folder's own children
// list.
func errorLogFilesDetail(ctx context.Context, sc *dbconn.ServerConn, logType gosmo.ErrorLogType) ([]string, [][]string, error) {
	files, err := sc.Server.EnumErrorLogs(ctx, logType)
	if err != nil {
		return nil, nil, err
	}
	rows := slicex.Map(files, func(f *gosmo.ErrorLogFile) []string {
		return []string{errorLogFileLabel(f), core.FormatBytes(f.SizeBytes)}
	})
	return []string{"Log", "Size"}, rows, nil
}

// errorLogFileDetail builds one log file leaf's detail view. The entry count
// is what makes it worth a round trip — the size and date are already in the
// label — so the log is read here as well as enumerated.
//
// An archive renumbered since the folder listed it (a cycle outside gossms) is
// refused, as the Log Viewer does: its number now names another file, whose size
// and entries would show under this one's label.
func errorLogFileDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	logType, logNum := node.data.LogType, node.data.LogNumber
	rows := [][]string{
		{"Log", logType.String()},
		{"File", node.label},
	}
	files, err := sc.Server.EnumErrorLogs(ctx, logType)
	listed := node.data.LogStamp
	if err != nil && listed != "" {
		return nil, nil, err // unchecked, the read could show another file
	}
	now := ""
	for _, f := range files {
		if f.Number == logNum {
			now = logFileStamp(f)
			rows = append(rows,
				[]string{"Last written", formatSQLDate(f.LastWritten)},
				[]string{"Size", core.FormatBytes(f.SizeBytes)})
			break
		}
	}
	if listed != "" && listed != now {
		return nil, nil, fmt.Errorf("the logs were recycled and %s is now another file: refresh the folder and pick it again",
			logFileShortLabel(node.data.logFileRef()))
	}
	entries, err := sc.Server.ReadLog(ctx, logType, logNum, gosmo.LogSearch{})
	if err != nil {
		return nil, nil, err
	}
	rows = append(rows, []string{"Entries", strconv.Itoa(len(entries))})
	if len(entries) > 0 {
		rows = append(rows,
			[]string{"First entry", formatSQLDate(entries[0].Date)},
			[]string{"Last entry", formatSQLDate(entries[len(entries)-1].Date)})
	}
	return propertyValueColumns, rows, nil
}

// backupDevicesFolderDetail lists every logical backup device. It reads gosmo
// independently of the tree, so the folder's filter is applied here too — over
// the gosmo objects, before the rows are built.
func backupDevicesFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	devices, err := sc.Server.BackupDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	devices = filterObjects(node.data.Filter, devices, func(d *gosmo.BackupDevice) nodeData {
		return nodeData{Name: d.Name}
	})

	rows := make([][]string, 0, len(devices))
	out := make([]nodeData, 0, len(devices))
	for _, d := range devices {
		rows = append(rows, []string{d.Name, d.Type, d.PhysicalName})
		out = append(out, nodeData{Type: NodeBackupDevice, Name: d.Name})
	}
	*objs = out
	return []string{"Name", "Type", "Physical Location"}, rows, nil
}

// backupDeviceDetail is one backup device's Property/Value view. What the
// device *holds* is not read here: RESTORE HEADERONLY opens the media, and a
// missing file or offline tape would make the Details pane report the device as
// unreadable. The Media Contents page of Backup Device Properties is where that
// read belongs.
func backupDeviceDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	d, err := sc.Server.BackupDeviceByName(ctx, node.data.Name)
	if err != nil {
		return nil, nil, err
	}
	return propertyRows(
		"Name", d.Name,
		"Type", d.Type,
		"Physical Location", d.PhysicalName,
	)
}

// serverTriggersFolderDetail lists every server-scope DDL and logon trigger.
// It reads gosmo independently of the tree, so the folder's filter is applied
// here too — over the gosmo objects, before the rows are built.
func serverTriggersFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	triggers, err := sc.Server.ServerTriggers(ctx)
	if err != nil {
		return nil, nil, err
	}
	triggers = filterObjects(node.data.Filter, triggers, func(t *gosmo.ServerTrigger) nodeData {
		return nodeData{Name: t.Name, CreateDate: t.CreateDate}
	})

	rows := make([][]string, 0, len(triggers))
	out := make([]nodeData, 0, len(triggers))
	for _, t := range triggers {
		rows = append(rows, []string{
			t.Name, enabledText(t.IsEnabled), strings.Join(t.Events, ", "),
			formatSQLDate(t.CreateDate), formatSQLDate(t.ModifyDate),
		})
		out = append(out, nodeData{Type: NodeServerTrigger, Name: t.Name})
	}
	*objs = out
	return []string{"Name", "Status", "Events", "Created", "Modified"}, rows, nil
}

// serverTriggerDetail is one server trigger's Property/Value view. The
// definition is not shown here — it is multi-line, which a grid row flattens;
// the Properties dialog's Definition page is where it belongs.
func serverTriggerDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	t, err := sc.Server.ServerTriggerByName(ctx, node.data.Name)
	if err != nil {
		return nil, nil, err
	}
	return propertyRows(
		"Name", t.Name,
		"Status", enabledText(t.IsEnabled),
		"Events", strings.Join(t.Events, ", "),
		"Created", formatSQLDate(t.CreateDate),
		"Modified", formatSQLDate(t.ModifyDate),
	)
}

// endpointsFolderDetail lists every endpoint on the server. It reads gosmo
// independently of the tree, so the folder's filter is applied here too — over
// the gosmo objects, before the rows are built.
func endpointsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	endpoints, err := sc.Server.Endpoints(ctx)
	if err != nil {
		return nil, nil, err
	}
	endpoints = filterObjects(node.data.Filter, endpoints, func(e *gosmo.Endpoint) nodeData {
		return nodeData{Name: e.Name}
	})

	rows := make([][]string, 0, len(endpoints))
	out := make([]nodeData, 0, len(endpoints))
	for _, e := range endpoints {
		rows = append(rows, []string{
			e.Name, e.Protocol, e.Type, endpointStateLabel(e.State),
			endpointPortText(e), e.Owner,
		})
		// IsSystem travels with the row object, not just the tree node: the
		// pane's own Delete reads these, and a built-in endpoint deleted from
		// here would fail on a statement SQL Server refuses.
		out = append(out, nodeData{Type: NodeEndpoint, Name: e.Name, IsSystem: e.IsSystem})
	}
	*objs = out
	return []string{"Name", "Protocol", "Type", "State", "Port", "Owner"}, rows, nil
}

// endpointDetail is one endpoint's Property/Value view.
func endpointDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	e, err := sc.Server.EndpointByName(ctx, node.data.Name)
	if err != nil {
		return nil, nil, err
	}
	return propertyRows(
		"Name", e.Name,
		"Protocol", e.Protocol,
		"Type", e.Type,
		"State", endpointStateLabel(e.State),
		"Port", endpointPortText(e),
		"Owner", e.Owner,
		"System endpoint", yesNo(e.IsSystem),
	)
}

// endpointPortText renders the listener port. A non-TCP endpoint has none, and
// the built-in TCP ones report 0 rather than the instance's real port — "0"
// in either column reads as a port the caller could connect to.
func endpointPortText(e *gosmo.Endpoint) string {
	if e.Port == 0 {
		return ""
	}
	return strconv.Itoa(e.Port)
}

// enabledText renders an is-enabled flag the way the Details pane and the
// Properties pages both name it.
func enabledText(enabled bool) string {
	if enabled {
		return "Enabled"
	}
	return "Disabled"
}
