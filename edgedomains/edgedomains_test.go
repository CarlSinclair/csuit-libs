package edgedomains

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "tok-SECRET-1234567890"

type fakeCF struct {
	t       *testing.T
	handler func(w http.ResponseWriter, r *http.Request)
	calls   int
}

func newConfig(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) (Config, *fakeCF) {
	t.Helper()
	f := &fakeCF{t: t, handler: h}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if got := r.Header.Get("Authorization"); got != "Bearer "+testToken {
			t.Errorf("authorization header = %q", got)
		}
		f.handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return Config{
		Token:    testToken,
		ZoneID:   "zone123",
		Target:   "edge.cmask.top",
		OwnZones: []string{"cproof.top"},
		HTTP:     srv.Client(),
		BaseURL:  srv.URL,
	}, f
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

const activeRecord = `{"id":"cf1","hostname":"a.example.com","status":"active","ssl":{"status":"active"}}`

func TestFromEnvDefaults(t *testing.T) {
	t.Setenv("EDGE_CF_TOKEN", " tok ")
	t.Setenv("EDGE_CF_ZONE_ID", "zone")
	t.Setenv("EDGE_CNAME_TARGET", "")
	t.Setenv("EDGE_OWN_ZONES", " CProof.top , ,example.org ")
	c := FromEnv()
	if c.Token != "tok" || c.ZoneID != "zone" {
		t.Fatalf("token/zone = %q/%q", c.Token, c.ZoneID)
	}
	if c.CNAMETarget() != "edge.cmask.top" {
		t.Fatalf("target = %q", c.CNAMETarget())
	}
	if len(c.OwnZones) != 2 || c.OwnZones[0] != "cproof.top" || c.OwnZones[1] != "example.org" {
		t.Fatalf("own zones = %v", c.OwnZones)
	}
	if !c.Enabled() {
		t.Fatal("expected enabled")
	}
}

func TestEnsureActive(t *testing.T) {
	c, f := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/zones/zone123/custom_hostnames" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var body registerBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.Hostname != "a.example.com" || body.SSL.Method != "http" || body.SSL.Type != "dv" || body.SSL.Settings.MinTLSVersion != "1.2" || body.SSL.BundleMethod != "ubiquitous" {
			t.Errorf("body = %+v", body)
		}
		writeJSON(w, 200, `{"success":true,"errors":[],"result":`+activeRecord+`}`)
	})
	st, err := c.Ensure(context.Background(), "A.Example.com")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if st.State != StateActive || st.CFID != "cf1" {
		t.Fatalf("status = %+v", st)
	}
	if f.calls != 1 {
		t.Fatalf("calls = %d", f.calls)
	}
}

func TestEnsurePending(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"errors":[],"result":{"id":"cf2","hostname":"a.example.com","status":"pending","ssl":{"status":"pending_validation"},"verification_errors":["does not CNAME to this zone"]}}`)
	})
	st, err := c.Ensure(context.Background(), "a.example.com")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if st.State != StatePendingDNS || st.CFID != "cf2" || st.Detail != "does not CNAME to this zone" {
		t.Fatalf("status = %+v", st)
	}
}

func TestMapState(t *testing.T) {
	cases := []struct {
		hs, ss string
		want   State
	}{
		{"active", "active", StateActive},
		{"active", "pending_validation", StatePendingCert},
		{"active", "", StatePendingCert},
		{"pending", "", StatePendingDNS},
		{"", "", StatePendingDNS},
		{"active", "timed_out", StateFailed},
		{"blocked", "", StateFailed},
		{"pending", "deleted", StateFailed},
		{"moved", "", StateFailed},
	}
	for _, tc := range cases {
		if got := mapState(tc.hs, tc.ss); got != tc.want {
			t.Errorf("mapState(%q,%q) = %s, want %s", tc.hs, tc.ss, got, tc.want)
		}
	}
}

func TestEnsureDuplicateAdopts(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			writeJSON(w, 409, `{"success":false,"errors":[{"code":1406,"message":"Duplicate custom hostname found."}],"result":null}`)
		case http.MethodGet:
			if got := r.URL.Query().Get("hostname"); got != "b.example.com" {
				t.Errorf("list hostname = %q", got)
			}
			writeJSON(w, 200, `{"success":true,"errors":[],"result":[{"id":"cf9","hostname":"b.example.com","status":"active","ssl":{"status":"active"}}]}`)
		default:
			t.Errorf("unexpected %s", r.Method)
		}
	})
	st, err := c.Ensure(context.Background(), "b.example.com")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if st.State != StateActive || st.CFID != "cf9" {
		t.Fatalf("status = %+v", st)
	}
}

func TestEnsureAPIFailure(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 400, `{"success":false,"errors":[{"code":1000,"message":"bad thing"}],"result":null}`)
	})
	st, err := c.Ensure(context.Background(), "c.example.com")
	if err == nil {
		t.Fatal("expected error")
	}
	if st.State != StateFailed || st.Detail != "cloudflare 1000" {
		t.Fatalf("status = %+v", st)
	}
	if !strings.Contains(err.Error(), "c.example.com") || !strings.Contains(err.Error(), "http 400") {
		t.Fatalf("error lacks context: %v", err)
	}
	assertNoToken(t, err)
}

func TestEnsureTransportFailureHidesToken(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {})
	c.BaseURL = "http://127.0.0.1:1"
	st, err := c.Ensure(context.Background(), "d.example.com")
	if err == nil {
		t.Fatal("expected error")
	}
	if st.State != StateFailed {
		t.Fatalf("state = %s", st.State)
	}
	assertNoToken(t, err)
}

func TestEnsureOwnZoneSkipsAPI(t *testing.T) {
	c, f := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, h := range []string{"cproof.top", "app.cproof.top"} {
		st, err := c.Ensure(context.Background(), h)
		if err != nil || st.State != StateOwnZone {
			t.Fatalf("%s: status = %+v err = %v", h, st, err)
		}
	}
	if c.OwnZone("notcproof.top") {
		t.Fatal("notcproof.top must not be an own zone")
	}
	if f.calls != 0 {
		t.Fatalf("calls = %d", f.calls)
	}
}

func TestDisabledRegistersNothing(t *testing.T) {
	var c Config
	st, err := c.Ensure(context.Background(), "e.example.com")
	if err != nil || st.State != StateDisabled {
		t.Fatalf("status = %+v err = %v", st, err)
	}
	if err := c.Remove(context.Background(), "cf1", "e.example.com"); err != nil {
		t.Fatalf("remove err = %v", err)
	}
}

func TestInvalidHostRejected(t *testing.T) {
	c, f := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request for invalid host")
	})
	bad := []string{
		"",
		"http://a.example.com",
		"a.example.com:443",
		"*.example.com",
		"1.2.3.4",
		"a_b.example.com",
		"localhost",
		"-a.example.com",
		"a..example.com",
		"a.example.com.",
		"a.example.com/path",
		strings.Repeat("a", 254),
	}
	for _, h := range bad {
		if _, err := c.Ensure(context.Background(), h); err == nil {
			t.Errorf("Ensure(%q) accepted", h)
		}
		if _, err := c.Check(context.Background(), "cf1", h); err == nil {
			t.Errorf("Check(%q) accepted", h)
		}
		if err := c.Remove(context.Background(), "cf1", h); err == nil {
			t.Errorf("Remove(%q) accepted", h)
		}
	}
	if f.calls != 0 {
		t.Fatalf("calls = %d", f.calls)
	}
}

func TestCheckNotFound(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zones/zone123/custom_hostnames/gone1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		writeJSON(w, 404, `{"success":false,"errors":[{"code":1408,"message":"not found"}],"result":null}`)
	})
	st, err := c.Check(context.Background(), "gone1", "a.example.com")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if st.State != StateFailed || st.Detail != "not_found" {
		t.Fatalf("status = %+v", st)
	}
}

func TestCheckByHostnameNoRecordIsPendingDNS(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"errors":[],"result":[]}`)
	})
	st, err := c.Check(context.Background(), "", "a.example.com")
	if err != nil || st.State != StatePendingDNS {
		t.Fatalf("status = %+v err = %v", st, err)
	}
}

func TestCheckActive(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"errors":[],"result":`+activeRecord+`}`)
	})
	st, err := c.Check(context.Background(), "cf1", "a.example.com")
	if err != nil || st.State != StateActive || st.CFID != "cf1" {
		t.Fatalf("status = %+v err = %v", st, err)
	}
}

func TestRemoveNotFoundIsOK(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s", r.Method)
		}
		writeJSON(w, 404, `{"success":false,"errors":[{"code":1408,"message":"not found"}],"result":null}`)
	})
	if err := c.Remove(context.Background(), "cf1", "a.example.com"); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveFailureReturnsError(t *testing.T) {
	c, _ := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 500, `{"success":false,"errors":[{"code":10000,"message":"boom"}],"result":null}`)
	})
	err := c.Remove(context.Background(), "cf1", "a.example.com")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "a.example.com") || !strings.Contains(err.Error(), "cf1") {
		t.Fatalf("error lacks host or id: %v", err)
	}
	assertNoToken(t, err)
}

func TestRemoveOwnZoneAndEmptyIDAreNoops(t *testing.T) {
	c, f := newConfig(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request")
	})
	if err := c.Remove(context.Background(), "cf1", "x.cproof.top"); err != nil {
		t.Fatalf("own zone err = %v", err)
	}
	if err := c.Remove(context.Background(), "", "a.example.com"); err != nil {
		t.Fatalf("empty id err = %v", err)
	}
	if f.calls != 0 {
		t.Fatalf("calls = %d", f.calls)
	}
}

func TestTokenAbsentFromErrors(t *testing.T) {
	scenarios := []func(w http.ResponseWriter, r *http.Request){
		func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 401, `{"success":false,"errors":[{"code":10000,"message":"auth"}]}`)
		},
		func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 502, `not json`) },
		func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, `{"success":true,"errors":[],"result":{"id":""}}`)
		},
	}
	for i, h := range scenarios {
		c, _ := newConfig(t, h)
		_, err1 := c.Ensure(context.Background(), "f.example.com")
		_, err2 := c.Check(context.Background(), "cf1", "f.example.com")
		err3 := c.Remove(context.Background(), "cf1", "f.example.com")
		for _, err := range []error{err1, err2, err3} {
			if err != nil {
				assertNoToken(t, err)
			}
		}
		if err1 == nil && err2 == nil && err3 == nil {
			t.Errorf("scenario %d produced no error", i)
		}
	}
}

func assertNoToken(t *testing.T, err error) {
	t.Helper()
	if strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("token leaked into error: %v", err)
	}
}
