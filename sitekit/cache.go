package sitekit

import (
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const SocketPath = "/landing/content"

type ContentCache struct {
	Fetch func() (string, error)
	mu    sync.Mutex
	at    time.Time
	val   Content
	have  bool
}

const contentTTL = time.Minute

func (c *ContentCache) Get() (Content, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.have && time.Since(c.at) < contentTTL {
		return c.val, nil
	}
	raw, err := c.Fetch()
	if err == nil {
		var parsed Content
		if parsed, err = ParseContent(raw); err == nil {
			c.val, c.at, c.have = parsed, time.Now(), true
			return parsed, nil
		}
	}
	logger.Error("landing content: fetch failed, serving last good (have=%v): %v", c.have, err)
	c.at = time.Now().Add(-contentTTL + 10*time.Second)
	if c.have {
		return c.val, nil
	}
	return Content{}, err
}
