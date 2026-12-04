package tourkit

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type Store interface {
	UserID(r *http.Request) (int64, bool)
	Set(uid int64, mask int64) error
	Enable(uid int64, mask int64) error
	Disable(uid int64, mask int64) error
	Mask(uid int64) (int64, error)
}

type HandlerOptions struct {
	Store    Store
	ErrorKey string
	Name     string
}

func Handler(o HandlerOptions) http.HandlerFunc {
	errKey := o.ErrorKey
	if errKey == "" {
		errKey = "system_error"
	}
	name := o.Name
	if name == "" {
		name = "tour"
	}
	reply := func(w http.ResponseWriter, status int, payload map[string]any) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			logger.Warn("%s: writing tour reply failed: %v", name, err)
		}
	}
	fail := func(w http.ResponseWriter, status int) {
		reply(w, status, map[string]any{"ok": false, "error": errKey})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			fail(w, http.StatusMethodNotAllowed)
			return
		}
		uid, ok := o.Store.UserID(r)
		if !ok {
			fail(w, http.StatusUnauthorized)
			return
		}
		if err := r.ParseForm(); err != nil {
			logger.Error("%s: parse failed uid=%d err=%v", name, uid, err)
			fail(w, http.StatusBadRequest)
			return
		}
		action := r.PostFormValue("action")
		rawBit := r.PostFormValue("bit")
		var err error
		switch {
		case action == "toggle":
			var cur int64
			if cur, err = o.Store.Mask(uid); err == nil {
				err = o.Store.Set(uid, ApplyToggle(cur, r.PostFormValue("enabled") != ""))
			}
		case action == "replay" && rawBit == "all":
			err = o.Store.Set(uid, AllBits)
		case action == "replay" || action == "done":
			bit, convErr := strconv.Atoi(rawBit)
			if convErr != nil || !ValidBit(bit) {
				logger.Error("%s: bad bit uid=%d action=%q bit=%q", name, uid, action, rawBit)
				fail(w, http.StatusBadRequest)
				return
			}
			if action == "replay" {
				err = o.Store.Enable(uid, BitMask(bit))
			} else {
				err = o.Store.Disable(uid, BitMask(bit))
			}
		default:
			logger.Error("%s: unknown action uid=%d action=%q", name, uid, action)
			fail(w, http.StatusBadRequest)
			return
		}
		if err != nil {
			logger.Error("%s: update failed uid=%d action=%q bit=%q err=%v", name, uid, action, rawBit, err)
			fail(w, http.StatusInternalServerError)
			return
		}
		reply(w, http.StatusOK, map[string]any{"ok": true})
	}
}

type SQLStore struct {
	DB     *sql.DB
	UserFn func(r *http.Request) (int64, bool)
}

func (s SQLStore) UserID(r *http.Request) (int64, bool) { return s.UserFn(r) }

func (s SQLStore) exec(query string, mask, uid int64) error {
	_, err := s.DB.Exec(query, mask, uid)
	return err
}

func (s SQLStore) Set(uid, mask int64) error {
	return s.exec("UPDATE users SET tour_enabled = ? WHERE id = ?", mask, uid)
}

func (s SQLStore) Enable(uid, mask int64) error {
	return s.exec("UPDATE users SET tour_enabled = tour_enabled | ? WHERE id = ?", mask, uid)
}

func (s SQLStore) Disable(uid, mask int64) error {
	return s.exec("UPDATE users SET tour_enabled = tour_enabled & ? WHERE id = ?", AllBits&^mask, uid)
}

func (s SQLStore) Mask(uid int64) (int64, error) {
	var m int64
	err := s.DB.QueryRow("SELECT tour_enabled FROM users WHERE id = ?", uid).Scan(&m)
	return m, err
}
