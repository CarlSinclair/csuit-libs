package passkeys

import (
	"errors"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// MemoryChallenges keeps challenges in this process. It suits an app that runs
// as a single process and has no Redis; a restart only drops sign-ins that were
// already in flight.
type MemoryChallenges struct {
	mu sync.Mutex
	m  map[string]memChallenge
}

type memChallenge struct {
	sd      webauthn.SessionData
	expires time.Time
}

var ErrChallengeMissing = errors.New("challenge missing or expired")

func (c *MemoryChallenges) Put(key string, sd *webauthn.SessionData, ttl time.Duration) error {
	if sd == nil {
		return errors.New("passkeys: nil session data")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]memChallenge{}
	}
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	c.m[key] = memChallenge{sd: *sd, expires: now.Add(ttl)}
	return nil
}

func (c *MemoryChallenges) Take(key string) (*webauthn.SessionData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	delete(c.m, key)
	if !ok || time.Now().After(v.expires) {
		return nil, ErrChallengeMissing
	}
	sd := v.sd
	return &sd, nil
}
