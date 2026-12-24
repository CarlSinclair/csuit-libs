package auditlog

import (
	"context"
	"sync"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Lazy is an audit trail whose database opens after the program starts. Config
// is asked until it gives a usable database, then the log is kept.
type Lazy struct {
	Config func() Config

	mu  sync.Mutex
	log *Log
}

// Log returns the trail, or why it is not available yet.
func (z *Lazy) Log() (*Log, error) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.log != nil {
		return z.log, nil
	}
	l, err := New(z.Config())
	if err != nil {
		return nil, err
	}
	z.log = l
	return l, nil
}

// Store writes an entry and returns its id, or 0 when it was not stored. The
// failure is logged here and not returned, because an audit write comes after
// the action it records and must not undo it.
func (z *Lazy) Store(e Entry) int64 {
	l, err := z.Log()
	if err != nil {
		logger.Error("audit entry %q user=%d entity=%q not stored, log unavailable: %v", e.Action, e.UserID, e.EntityID, err)
		return 0
	}
	id, err := l.WriteID(context.Background(), e)
	if err != nil {
		logger.Error("audit entry %q user=%d entity=%q not stored: %v", e.Action, e.UserID, e.EntityID, err)
		return 0
	}
	return id
}
