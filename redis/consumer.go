package redis

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Several processes, on one server or more, may listen to the same queue. Each
// keeps what it took in a list of its own and shows it is alive with a key that
// expires. When that key is gone, whichever process notices first puts the dead
// one's items back in the queue. No process is special.
//
// Delivery is at least once: a process that stalls for longer than consumerTTL
// counts as dead, and its items are then handled a second time.
var (
	consumerBeat = 15 * time.Second
	consumerTTL  = 60 * time.Second

	consumerID = newConsumerID()

	attendedMu sync.Mutex
	attended   = map[string]bool{}
)

// The check and the move are one step, so two processes cannot both requeue the
// same items and a process that came back is not robbed.
var requeueDeadScript = goredis.NewScript(`
if redis.call("EXISTS", KEYS[1]) == 1 then
  return -1
end
local n = 0
while redis.call("LMOVE", KEYS[2], KEYS[3], "LEFT", "RIGHT") do
  n = n + 1
end
redis.call("SREM", KEYS[4], ARGV[1])
return n`)

func newConsumerID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		panic("redis: no randomness for the consumer id: " + err.Error())
	}
	return hex.EncodeToString(raw)
}

func processingOf(queueName, id string) string { return queueName + ":processing:" + id }
func aliveKey(queueName, id string) string     { return Key(queueName + ":alive:" + id) }
func consumersKey(queueName string) string     { return Key(queueName + ":consumers") }

// attend announces this process as a listener of the queue before it takes an
// item, and keeps watching the queue from then on.
func attend(queueName string) error {
	if err := beat(queueName); err != nil {
		return fmt.Errorf("announce listener of %s: %w", queueName, err)
	}
	attendedMu.Lock()
	defer attendedMu.Unlock()
	if !attended[queueName] {
		attended[queueName] = true
		go watchConsumers(queueName)
	}
	return nil
}

func beat(queueName string) error {
	pipe := Client().TxPipeline()
	pipe.SAdd(Ctx, consumersKey(queueName), consumerID)
	pipe.Set(Ctx, aliveKey(queueName, consumerID), "1", consumerTTL)
	_, err := pipe.Exec(Ctx)
	return err
}

func watchConsumers(queueName string) {
	missing := map[string]bool{}
	tick := time.NewTicker(consumerBeat)
	defer tick.Stop()
	for {
		if Client() != nil {
			key := "redis.consumers:" + queueName
			err := beat(queueName)
			if err == nil {
				missing, err = requeueDead(queueName, missing)
			}
			if err != nil {
				logger.Persistent(key, 3, 10*time.Minute, "Redis: watching the listeners of queue=%s failed err=%v", queueName, err)
			} else {
				logger.ResetPersistent(key)
			}
		}
		<-tick.C
	}
}

// requeueDead gives back the items of listeners that were already missing on
// the previous pass and still are. The second look gives everyone time to
// announce themselves again after Redis itself was away. It returns who is
// missing now.
func requeueDead(queueName string, before map[string]bool) (map[string]bool, error) {
	missing := map[string]bool{}
	ids, err := Client().SMembers(Ctx, consumersKey(queueName)).Result()
	if err != nil {
		return missing, fmt.Errorf("list listeners: %w", err)
	}
	for _, id := range ids {
		if id == consumerID {
			continue
		}
		alive, err := Client().Exists(Ctx, aliveKey(queueName, id)).Result()
		if err != nil {
			return missing, fmt.Errorf("look for listener %s: %w", id, err)
		}
		if alive > 0 {
			continue
		}
		if !before[id] {
			missing[id] = true
			continue
		}
		n, err := requeueDeadScript.Run(Ctx, Client(),
			[]string{aliveKey(queueName, id), Key(processingOf(queueName, id)), Key(queueName), consumersKey(queueName)}, id).Int()
		if err != nil {
			missing[id] = true
			return missing, fmt.Errorf("requeue items of listener %s: %w", id, err)
		}
		if n > 0 {
			logger.Warn("Redis: requeued %d item(s) left by a listener that stopped queue=%s listener=%s", n, queueName, id)
		}
	}
	return missing, nil
}
