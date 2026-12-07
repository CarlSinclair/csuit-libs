package secretbox

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const HistorySuffix = "__previous"

var ErrNoPrevious = errors.New("no previous value is stored")

// History keeps the previous value of a setting under key+HistorySuffix so a bad rotation can be undone.
type History struct {
	Get func(key string) string
	Set func(key, value string) error
}

func (s History) Previous(key string) string { return s.Get(key + HistorySuffix) }

func (s History) Has(key string) bool { return strings.TrimSpace(s.Previous(key)) != "" }

func (s History) Save(key, value string) error {
	if value != "" {
		if old := s.Get(key); old != "" && old != value {
			if err := s.Set(key+HistorySuffix, old); err != nil {
				logger.Error("secret history: keeping the previous value of %q failed: %v", key, err)
				return fmt.Errorf("keeping the previous value of %s: %w", key, err)
			}
		}
	}
	if err := s.Set(key, value); err != nil {
		logger.Error("secret history: saving %q failed: %v", key, err)
		return err
	}
	return nil
}

func (s History) Stash(key, previous string) error {
	if strings.TrimSpace(previous) == "" {
		return nil
	}
	if err := s.Set(key+HistorySuffix, previous); err != nil {
		logger.Error("secret history: stashing the previous value of %q failed: %v", key, err)
		return err
	}
	return nil
}

func (s History) Restore(key string) error {
	prev := s.Previous(key)
	if strings.TrimSpace(prev) == "" {
		return fmt.Errorf("%s: %w", key, ErrNoPrevious)
	}
	if err := s.Set(key, prev); err != nil {
		logger.Error("secret history: restoring %q failed: %v", key, err)
		return err
	}
	return nil
}
