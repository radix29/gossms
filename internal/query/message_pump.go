package query

import (
	"context"
	"sync"

	"github.com/golang-sql/sqlexp"
)

// messagePump moves one batch's messages out of the driver's queue as they
// arrive, into one with no limit.
//
// The driver's queue holds 15, and its reader goroutine blocks on a full one.
// NextResultSet waits for that same goroutine to reach the next statement's
// DONE or columns, so reading messages only between calls hung forever on a
// statement sending more than 15 after a result set: SELECT 1; DBCC CHECKDB.
// Rows stay bounded: they travel on the driver's token channel, not here.
type messagePump struct {
	mu     sync.Mutex
	queued []sqlexp.RawMessage
	ready  chan struct{} // capacity 1: queued went non-empty

	// taken is what next has claimed from queued and not yet returned; only the
	// goroutine calling next touches it.
	taken []sqlexp.RawMessage
}

// startMessagePump pumps retmsg until ctx is done, which the caller must see to
// when the batch ends: the stream itself has no closing message. Call it only
// after QueryContext returned, since the driver initialises retmsg there.
func startMessagePump(ctx context.Context, retmsg *sqlexp.ReturnMessage) *messagePump {
	p := &messagePump{ready: make(chan struct{}, 1)}
	go func() {
		for ctx.Err() == nil {
			p.push(retmsg.Message(ctx))
		}
	}()
	return p
}

func (p *messagePump) push(m sqlexp.RawMessage) {
	p.mu.Lock()
	p.queued = append(p.queued, m)
	p.mu.Unlock()
	select {
	case p.ready <- struct{}{}:
	default:
	}
}

// next returns the oldest message, waiting for one. Once ctx is done and
// nothing is queued it returns MsgNextResultSet, as ReturnMessage.Message does,
// so the caller's NextResultSet reports the end.
func (p *messagePump) next(ctx context.Context) sqlexp.RawMessage {
	for len(p.taken) == 0 {
		p.mu.Lock()
		p.taken, p.queued = p.queued, nil
		p.mu.Unlock()
		if len(p.taken) > 0 {
			break
		}
		select {
		case <-p.ready:
		case <-ctx.Done():
			return sqlexp.MsgNextResultSet{}
		}
	}
	m := p.taken[0]
	p.taken[0] = nil
	p.taken = p.taken[1:]
	return m
}
