package tenantboot

import (
	"net"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// Watch calls Fetch for the life of the process, so a call that leaves its
// connection open grows both the tenant and the controller without bound.
func TestSocketCallsCloseTheirConnections(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "b.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var open, seen atomic.Int32
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"port":1,"dir_name":"x"}`))
		}),
		ConnState: func(_ net.Conn, s http.ConnState) {
			switch s {
			case http.StateNew:
				open.Add(1)
				seen.Add(1)
			case http.StateClosed:
				open.Add(-1)
			}
		},
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	for i := 0; i < 5; i++ {
		if _, err := Fetch(sock); err != nil {
			t.Fatal(err)
		}
		if err := PostJSON(sock, "/x", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for end := time.Now().Add(5 * time.Second); open.Load() > 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if seen.Load() == 0 || open.Load() != 0 {
		t.Fatalf("%d of %d connections still open", open.Load(), seen.Load())
	}
}
