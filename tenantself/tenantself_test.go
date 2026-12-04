package tenantself

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func serve(t *testing.T, h http.Handler) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "b.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	Use(Config{SocketPath: sock, PublicHost: "example.test"})
	t.Cleanup(func() {
		srv.Close()
		os.RemoveAll(dir)
	})
}

func TestAttachDomainOK(t *testing.T) {
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/self/attach-domain" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "host": "shop.example.com", "cname_target": "t.example.test"})
	}))
	host, target, err := AttachDomain("Shop.Example.com")
	if err != nil || host != "shop.example.com" || target != "t.example.test" {
		t.Fatalf("got %q %q %v", host, target, err)
	}
}

func TestAttachDomainDeclined(t *testing.T) {
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "dns_not_ready", "cname_target": "t.example.test", "host": "shop.example.com"})
	}))
	_, _, err := AttachDomain("shop.example.com")
	var de *DomainError
	if !errors.As(err, &de) || de.Code != "dns_not_ready" || de.Target != "t.example.test" {
		t.Fatalf("expected DomainError dns_not_ready, got %v", err)
	}
}

func TestDetachDomainDeclinedSurfaces(t *testing.T) {
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "code": "nope"})
	}))
	if err := RequestDetachDomain("x.example.com"); err == nil {
		t.Fatal("declined detach must return an error")
	}
}

func TestAttachDomainSlotSendsSlot(t *testing.T) {
	var got map[string]string
	serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "host": "portal.example.com", "cname_target": "t.example.test"})
	}))
	if _, _, err := AttachDomainSlot("portal", "portal.example.com"); err != nil {
		t.Fatal(err)
	}
	if got["slot"] != "portal" || got["host"] != "portal.example.com" {
		t.Fatalf("request body %v", got)
	}
}
