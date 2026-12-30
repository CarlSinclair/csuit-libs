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
	mu    sync.Mutex
	kept  map[string]avatar
	names map[string]chatName
}

type chatName struct {
	name    string
	expires time.Time
}

// Username is the public name of a linked account without the @, empty when it
// has none. It is asked for once a day.
func (a *Avatars) Username(ctx context.Context, bot *Bot, chatID string) (string, error) {
	chatID = strings.TrimSpace(chatID)
	a.mu.Lock()
	e, ok := a.names[chatID]
	a.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e.name, nil
	}
	info, err := bot.GetChat(ctx, chatID)
	if err != nil {
		return "", fmt.Errorf("telegram username chat_id=%s: %w", chatID, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.names == nil || len(a.names) >= avatarMaxItems {
		a.names = map[string]chatName{}
	}
	a.names[chatID] = chatName{name: info.Username, expires: time.Now().Add(avatarTTL)}
	return info.Username, nil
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
	if werr := writeAvatar(w, data, kind, cache); werr != nil && err == nil {
		err = fmt.Errorf("telegram avatar chat_id=%s: write: %w", chatID, werr)
	}
	return err
}

// ServeNoPhoto answers with the plain Telegram picture.
func ServeNoPhoto(w http.ResponseWriter) error {
	if err := writeAvatar(w, noAvatar, "image/png", "no-store"); err != nil {
		return fmt.Errorf("telegram avatar: write the plain picture: %w", err)
	}
	return nil
}

func writeAvatar(w http.ResponseWriter, data []byte, kind, cache string) error {
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", cache)
	_, err := w.Write(data)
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
