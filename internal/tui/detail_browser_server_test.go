package tui

import (
	"database/sql/driver"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
)

func TestServerDetailsStagesOwnTheirRows(t *testing.T) {
	for _, failed := range []bool{false, true} {
		for _, stale := range []bool{false, true} {
			name := "success"
			if failed {
				name = "unavailable"
			}
			if stale {
				name += "/superseded"
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					memoryGate, processorGate, diskGate := make(chan struct{}), make(chan struct{}), make(chan struct{})
					releaseMemory := sync.OnceFunc(func() { close(memoryGate) })
					releaseProcessor := sync.OnceFunc(func() { close(processorGate) })
					releaseDisk := sync.OnceFunc(func() { close(diskGate) })
					defer releaseMemory()
					defer releaseProcessor()
					defer releaseDisk()
					memory := fakeResponse{match: "available_physical_memory_kb", cols: 4,
						rows: [][]driver.Value{{int64(8192), int64(2048), int64(4096), int64(3072)}}, block: memoryGate}
					processor := fakeResponse{match: "SELECT cpu_count, hyperthread_ratio", cols: 2,
						rows: [][]driver.Value{{int64(4), int64(2)}}, block: processorGate}
					if failed {
						memory.err, processor.err = errors.New("memory unavailable"), errors.New("processors unavailable")
					}
					sc, inst := newGConn(t, memory, processor,
						fakeResponse{match: "SELECT cpu_id, parent_node_id", cols: 2,
							rows: [][]driver.Value{{int64(0), int64(0)}, {int64(1), int64(1)}}},
						fakeResponse{match: "CROSS APPLY sys.dm_os_volume_stats", cols: 5,
							rows: [][]driver.Value{{`C:\`, "Data", `C:\Data\master.mdf`, 8192.0, 4096.0}}, block: diskGate})
					a := newTestApp()
					browser := a.newDetailBrowser()
					a.detailBrowser = browser
					browser.SetBounds(0, 0, 80, 12)
					defer browser.Close()
					node := &explorerNode{label: "server", data: nodeData{Type: NodeServer, conn: sc}}
					browser.ShowNodeDetails(a, node)
					synctest.Wait()
					if len(inst.Reads(memory.match)) != 1 {
						t.Fatal("server loader did not reach the memory read")
					}
					a.drainPending()
					initial := browser.base.rows
					memoryRow := mustPropertyRowIndex(initial, "Available Memory (MB)")
					numaRow := mustPropertyRowIndex(initial, "NUMA Nodes")
					assertLoading := func() {
						t.Helper()
						if initial[memoryRow][1] != "Loading..." || initial[numaRow][1] != "Loading..." {
							t.Fatalf("worker changed visible rows before the UI callback: %v, %v",
								initial[memoryRow], initial[numaRow])
						}
					}
					assertLoading()
					browser.grid.SetSelectedRow(memoryRow)
					selected := browser.grid.SelectedRow()
					scroll := browser.grid.ScrollRow()
					releaseMemory()
					synctest.Wait()
					if len(inst.Reads(processor.match)) != 1 {
						t.Fatal("server loader did not reach the processor read")
					}
					assertLoading()
					releaseProcessor()
					synctest.Wait()
					if len(inst.Reads("CROSS APPLY sys.dm_os_volume_stats")) != 1 || a.wake.Pending() == 0 {
						t.Fatal("memory/NUMA completion was not queued before the disk read")
					}
					assertLoading()
					if stale {
						browser.ShowNodeDetails(a, nil)
					}
					a.drainPending()
					if stale {
						assertLoading()
						if len(browser.base.rows) != 0 || browser.cache[node] != nil {
							t.Fatal("obsolete backfill revived the old server view")
						}
					} else {
						wantMemory, wantNUMA := formatMB(2048), "2"
						if failed {
							wantMemory, wantNUMA = "N/A", "N/A"
						}
						if initial[memoryRow][1] != wantMemory || initial[numaRow][1] != wantNUMA {
							t.Fatalf("accepted backfill = %v, %v", initial[memoryRow], initial[numaRow])
						}
						if browser.grid.SelectedRow() != selected || browser.grid.ScrollRow() != scroll {
							t.Fatal("backfill reset selection or scroll")
						}
						if browser.run.Idle() || browser.cache[node] != nil {
							t.Fatal("server load completed before its disk read")
						}
					}
					releaseDisk()
					synctest.Wait()
					a.drainPending()
					if stale {
						if len(browser.base.rows) != 0 || browser.cache[node] != nil {
							t.Fatal("obsolete final disk stage revived or cached the server")
						}
						return
					}
					result := browser.cache[node]
					if !browser.run.Idle() || result == nil || result.err != nil || len(result.rows) != len(initial)+1 {
						t.Fatal("final disk stage did not complete and cache the server rows")
					}
					if result.rows[memoryRow][1] != initial[memoryRow][1] || result.rows[numaRow][1] != initial[numaRow][1] {
						t.Fatal("final result lost the accepted memory/NUMA values")
					}
					if result.rows[len(initial)][1] == "" {
						t.Fatal("final disk value is missing")
					}
					result.rows[memoryRow][1] = "replacement"
					if initial[memoryRow][1] == "replacement" {
						t.Fatal("final result shares mutable cells with the partial stage")
					}
				})
			})
		}
	}
}
