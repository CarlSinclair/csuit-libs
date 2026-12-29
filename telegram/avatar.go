package telegram

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	avatarTTL      = 24 * time.Hour
	avatarNoneTTL  = time.Hour
	avatarMaxBytes = 2 << 20
	avatarMaxItems = 500
)

// ErrNoPhoto means the account has no profile photo, or hides it from bots.
var ErrNoPhoto = errors.New("telegram: the chat has no photo")

//go:embed avatar.png
var noAvatar []byte

type avatar struct {
	data    []byte
	kind    string
	expires time.Time
}

// Avatars fetches the profile photos of linked accounts and keeps them in
// memory for a day. The zero value is ready to use.
type Avatars struct {
	mu   sync.Mutex
	kept map[string]avatar
}

// Get returns the photo of the chat and its content type, or ErrNoPhoto.
func (a *Avatars) Get(ctx context.Context, bot *Bot, chatID string) ([]byte, string, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil, "", errors.New("telegram avatar: empty chat id")
	}
	a.mu.Lock()
	e, ok := a.kept[chatID]
	a.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		if e.data == nil {
			return nil, "", ErrNoPhoto
		}
		return e.data, e.kind, nil
	}
	info, err := bot.GetChat(ctx, chatID)
	if err != nil {
		return nil, "", fmt.Errorf("telegram avatar chat_id=%s: %w", chatID, err)
	}
	if info.Photo == nil || info.Photo.BigFileID == "" {
		a.keep(chatID, avatar{expires: time.Now().Add(avatarNoneTTL)})
		return nil, "", ErrNoPhoto
	}
	path, err := bot.GetFile(ctx, info.Photo.BigFileID)
	if err != nil {
		return nil, "", fmt.Errorf("telegram avatar chat_id=%s: %w", chatID, err)
	}
	data, _, err := bot.DownloadFile(ctx, path, avatarMaxBytes)
	if err != nil {
		return nil, "", fmt.Errorf("telegram avatar chat_id=%s: %w", chatID, err)
	}
	kind := http.DetectContentType(data)
	if !strings.HasPrefix(kind, "image/") {
		return nil, "", fmt.Errorf("telegram avatar chat_id=%s: unexpected content type %q", chatID, kind)
	}
	a.keep(chatID, avatar{data: data, kind: kind, expires: time.Now().Add(avatarTTL)})
	return data, kind, nil
}

// Serve answers with the photo of the chat, or with a plain Telegram picture
// when it has none. The error, for the caller to log, says why a photo that may
// exist, or the answer itself, could not be delivered.
func (a *Avatars) Serve(w http.ResponseWriter, r *http.Request, bot *Bot, chatID string) error {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	data, kind, err := a.Get(ctx, bot, chatID)
	cache := "private, max-age=3600"
	if err != nil {
		data, kind = noAvatar, "image/png"
		if errors.Is(err, ErrNoPhoto) {
			err = nil
		} else {
			cache = "no-store"
		}
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", cache)
	if _, werr := w.Write(data); werr != nil && err == nil {
		err = fmt.Errorf("telegram avatar chat_id=%s: write: %w", chatID, werr)
	}
	return err
}

func (a *Avatars) keep(chatID string, e avatar) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.kept == nil || len(a.kept) >= avatarMaxItems {
		a.kept = map[string]avatar{}
	}
	a.kept[chatID] = e
}
