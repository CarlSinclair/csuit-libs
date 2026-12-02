package secrethistory

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const Suffix = "__previous"

var ErrNoPrevious = errors.New("no previous value is stored")

type Store struct {
	Get func(key string) string
	Set func(key, value string) error
}

func (s Store) Previous(key string) string { return s.Get(key + Suffix) }

func (s Store) Has(key string) bool { return strings.TrimSpace(s.Previous(key)) != "" }

func (s Store) Save(key, value string) error {
	if value != "" {
		if old := s.Get(key); old != "" && old != value {
			if err := s.Set(key+Suffix, old); err != nil {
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

func (s Store) Stash(key, previous string) error {
	if strings.TrimSpace(previous) == "" {
		return nil
	}
	if err := s.Set(key+Suffix, previous); err != nil {
		logger.Error("secret history: stashing the previous value of %q failed: %v", key, err)
		return err
	}
	return nil
}

func (s Store) Restore(key string) error {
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
