package activity

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func testPollerSources(t *testing.T, run func(*testing.T, Source)) {
	t.Helper()
	for _, tc := range []struct {
		name string
		src  Source
	}{{"query", nil}, {"native", &fakeSource{}}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { run(t, tc.src) })
		})
	}
}

func TestPollerPauseTriggerResumeRateAndFailure(t *testing.T) {
	testPollerSources(t, func(t *testing.T, src Source) {
		var calls atomic.Int64
		var fail atomic.Bool
		p := NewPoller(src, func(context.Context) (*int, error) {
			v := int(calls.Add(1))
			if fail.Load() {
				return nil, errors.New("source denied")
			}
			return &v, nil
		}, nil, nil)
		defer p.Stop()
		go p.Run(context.Background(), 15*time.Minute)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("initial reads %d", calls.Load())
		}
		p.SetPaused(true)
		synctest.Wait()
		time.Sleep(time.Hour)
		if calls.Load() != 1 {
			t.Fatal("read while paused")
		}
		p.Trigger()
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("manual refresh reads = %d, want 2", calls.Load())
		}
		time.Sleep(time.Hour)
		if calls.Load() != 2 {
			t.Fatal("manual refresh resumed polling")
		}
		p.SetPaused(false)
		synctest.Wait()
		if calls.Load() != 3 {
			t.Fatal("resume did not read immediately")
		}
		fail.Store(true)
		time.Sleep(15 * time.Minute)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatalf("scheduled read %d", calls.Load())
		}
		time.Sleep(14 * time.Minute)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatal("failure retried before selected rate")
		}
		p.SetRate(time.Hour)
		synctest.Wait()
		time.Sleep(59 * time.Minute)
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatal("rate change lost to failure cap")
		}
		fail.Store(false)
		time.Sleep(time.Minute)
		synctest.Wait()
		if calls.Load() != 5 {
			t.Fatal("new rate did not retry")
		}
		p.Stop()
		synctest.Wait()
		time.Sleep(2 * time.Hour)
		if calls.Load() != 5 {
			t.Fatal("read after stop")
		}
	})
}

func TestPollerCoalescesDuringReadAndStopCancels(t *testing.T) {
	testPollerSources(t, func(t *testing.T, src Source) {
		calls, delivered, reported := 0, 0, 0
		release := make(chan struct{})
		cancelled := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		p := NewPoller(src, func(ctx context.Context) (*int, error) {
			calls++
			if calls == 1 {
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			} else {
				<-ctx.Done()
				close(cancelled)
				return nil, ctx.Err()
			}

			v := calls
			return &v, nil
		}, func(int) { delivered++ }, func(error) { reported++ })
		done := make(chan struct{})
		go func() { p.Run(ctx, time.Hour); close(done) }()
		defer func() { cancel(); <-done }()
		synctest.Wait()
		for range 100 {
			p.Trigger()
		}
		synctest.Wait()
		if calls != 1 {
			t.Fatal("overlapping probe")
		}
		close(release)
		synctest.Wait()
		if calls != 2 || delivered != 1 {
			t.Fatalf("calls=%d delivered=%d", calls, delivered)
		}
		p.Stop()
		synctest.Wait()
		select {
		case <-cancelled:
		default:
			t.Fatal("Stop failed to cancel probe")
		}
		select {
		case <-done:
		default:
			t.Fatal("Run did not exit")
		}
		if reported != 0 {
			t.Fatal("cancelled read delivered an error")
		}
	})
}

func TestPollerRetriesAfterReadCompletion(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
	}{{"success", false}, {"failure", true}} {
		t.Run(tc.name, func(t *testing.T) {
			testPollerSources(t, func(t *testing.T, src Source) {
				var calls atomic.Int64
				p := NewPoller(src, func(ctx context.Context) (*int, error) {
					value := int(calls.Add(1))
					select {
					case <-time.After(2 * time.Minute):
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					if tc.fail {
						return nil, errors.New("source denied")
					}
					return &value, nil
				}, nil, nil)
				defer p.Stop()
				go p.Run(context.Background(), 15*time.Minute)
				synctest.Wait()
				time.Sleep(16 * time.Minute)
				synctest.Wait()
				if calls.Load() != 1 {
					t.Fatal("read occurred before a full refresh interval after completion")
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				if calls.Load() != 2 {
					t.Fatal("next read did not start at minute 17")
				}
				p.Stop()
				synctest.Wait()
			})
		})
	}
}

func TestPollerNativePermissionGate(t *testing.T) {
	for _, tc := range []struct {
		src  *fakeSource
		want error
	}{{&fakeSource{noPerm: true}, ErrNoPermission}, {deadSource(), errUnreachable}} {
		var got error
		p := NewPoller(tc.src, func(context.Context) (*int, error) {
			t.Fatal("probe ran despite a failed native permission check")
			return nil, nil
		}, nil, func(err error) { got = err })
		p.Run(t.Context(), time.Second)
		if !errors.Is(got, tc.want) {
			t.Fatalf("permission failure = %v, want %v", got, tc.want)
		}
	}
}

func TestPollerStopBeforeRunDoesNotProbe(t *testing.T) {
	testPollerSources(t, func(t *testing.T, src Source) {
		p := NewPoller(src, func(context.Context) (*int, error) {
			t.Fatal("stopped poller started a read")
			return nil, nil
		}, nil, func(err error) { t.Fatalf("stopped poller reported %v", err) })
		p.Stop()
		p.Run(t.Context(), time.Second)
	})
}
