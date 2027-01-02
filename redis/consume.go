package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// ErrTryAgain, returned or wrapped by the handler of Consume, puts the item back
// in the queue instead of counting it as handled.
var ErrTryAgain = errors.New("not finished, try again")

var consumePause = 2 * time.Second

// Consume hands the items of a queue to handle, one at a time, until ctx ends.
// An item leaves the queue when handle returns. Any error but ErrTryAgain is
// logged and the item is dropped: handling it again would fail again.
//
// Delivery is at least once: after a crash the item comes again, so handle must
// be able to tell what it already did. A process calls it once per queue.
func Consume(ctx context.Context, queueName string, handle func(payload []byte) error) {
	key := "redis.consume:" + queueName
	pause := func() {
		select {
		case <-ctx.Done():
		case <-time.After(consumePause):
		}
	}
	giveBack := false
	for {
		if giveBack {
			if _, err := RequeueOwn(queueName); err != nil {
				logger.Persistent(key, 5, 10*time.Minute, "Redis.Consume: giving an unfinished item back failed queue=%s err=%v", queueName, err)
				if ctx.Err() != nil {
					return
				}
				pause()
				continue
			}
			giveBack = false
		}
		if ctx.Err() != nil {
			return
		}
		payload, found, err := DequeueReliable(queueName, 5*time.Second)
		if err != nil {
			logger.Persistent(key, 5, 10*time.Minute, "Redis.Consume: dequeue failed queue=%s err=%v", queueName, err)
			pause()
			continue
		}
		logger.ResetPersistent(key)
		if !found {
			continue
		}
		err = handleOne(payload, handle)
		if errors.Is(err, ErrTryAgain) {
			logger.Warn("Redis.Consume: item goes back in the queue queue=%s: %v", queueName, err)
			giveBack = true
			pause()
			continue
		}
		if err != nil {
			logger.Error("Redis.Consume: item dropped queue=%s bytes=%d: %v", queueName, len(payload), err)
		}
		if err := Ack(queueName, payload); err != nil {
			logger.Error("Redis.Consume: item handled but not removed, it comes again after a restart queue=%s: %v", queueName, err)
		}
	}
}

func handleOne(payload []byte, handle func([]byte) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.SentryRecover(r)
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return handle(payload)
}
