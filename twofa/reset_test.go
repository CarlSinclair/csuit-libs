package twofa

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/redis/embedded"
)

func TestConfirmReset(t *testing.T) {
	opts, stop, err := embedded.Start("tf-reset:")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	redis.Configure(opts)
	redis.Init("")
	defer redis.Close()

	off := false
	for _, c := range []struct {
		name     string
		all      bool
		enabled  []Method
		approved []Method
		code     string
		asked    bool
		want     string
	}{
		{"email only", false, []Method{MethodEmail}, nil, "", false, ""},
		{"passkey missing", false, []Method{MethodEmail, MethodPasskey}, nil, "", true, "proof_required"},
		{"passkey given", false, []Method{MethodEmail, MethodPasskey}, []Method{MethodPasskey}, "", true, ""},
		{"no code", false, []Method{MethodTOTP, MethodEmail}, nil, "", true, "proof_required"},
		{"email does not count", false, []Method{MethodTOTP, MethodEmail}, []Method{MethodEmail}, "", true, "proof_required"},
		{"wrong code", false, []Method{MethodTOTP, MethodEmail}, nil, "nope", true, "invalid_code"},
		{"right code", false, []Method{MethodTOTP, MethodEmail}, nil, "RECOVERY", true, ""},
		{"telegram missing", false, []Method{MethodTelegram, MethodEmail}, nil, "", true, "proof_required"},
		{"code without authenticator", false, []Method{MethodTelegram, MethodEmail}, nil, "RECOVERY", true, "proof_required"},
		{"telegram approved", false, []Method{MethodTelegram, MethodEmail}, []Method{MethodTelegram}, "", true, ""},
		{"all needs both", true, []Method{MethodTOTP, MethodTelegram, MethodEmail}, nil, "RECOVERY", true, "proof_required"},
		{"all given", true, []Method{MethodTOTP, MethodTelegram, MethodEmail}, []Method{MethodTelegram}, "RECOVERY", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &SignIn[int64]{
				ID: func(u int64) int64 { return u },
				Proof: func(*http.Request, int64) (Prefs, []Method, error) {
					return Prefs{Require: &off, All: c.all}, c.enabled, nil
				},
				TOTPSecret:   func(int64) (string, error) { return "", nil },
				ClaimStep:    func(int64, int64) bool { return true },
				RecoveryCode: func(_ int64, code string) bool { return code == "RECOVERY" },
			}
			tenant := "reset " + c.name
			for _, m := range c.approved {
				if err := MarkReauth(tenant, 7, m); err != nil {
					t.Fatal(err)
				}
			}
			asked, key := s.ConfirmReset(httptest.NewRequest("POST", "/auth/reset", nil), 7, tenant, c.code)
			if asked != c.asked || key != c.want {
				t.Fatalf("asked=%v key=%q, want %v %q", asked, key, c.asked, c.want)
			}
		})
	}
}
