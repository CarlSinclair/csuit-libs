// Package tenantboot is the tenant side of the controller bootstrap socket.
// A tenant process owns no configuration files: at start it asks the
// controller over a Unix socket, and the controller identifies it by the
// peer credentials of the connection (SO_PEERCRED), never by a token.
package tenantboot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type Bootstrap struct {
	DirName    string            `json:"dir_name"`
	Host       string            `json:"host"`
	AdminEmail string            `json:"admin_email"`
	Lang       string            `json:"lang"`
	Port       int               `json:"port"`
	StorePort  int               `json:"store_port"`
	StoreHost  string            `json:"store_host"`
	PublicHost string            `json:"public_host"`
	AdminHost  string            `json:"admin_host,omitempty"`
	DataDir    string            `json:"data_dir"`
	Status     string            `json:"status"`
	Secrets    map[string]string `json:"secrets"`
	Settings   map[string]string `json:"settings"`
	Demo       bool              `json:"demo,omitempty"`
	Plan       string            `json:"plan,omitempty"`
	Limits     map[string]int    `json:"limits,omitempty"`
	Features   map[string]bool   `json:"features,omitempty"`
}

func SocketPath(app string) string { return "/run/" + app + "-platform/bootstrap.sock" }

// Available reports whether this host runs a controller for app.
func Available(app string) bool {
	_, err := os.Stat(SocketPath(app))
	return err == nil
}

// Fetch asks the controller socket for this process's configuration.
func Fetch(socketPath string) (*Bootstrap, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		}},
	}
	resp, err := client.Get("http://controller/bootstrap")
	if err != nil {
		return nil, fmt.Errorf("tenantboot: socket %s: %w", socketPath, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("tenantboot: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tenantboot: refused: %s: %s", resp.Status, string(body))
	}
	var b Bootstrap
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, fmt.Errorf("tenantboot: decode: %w", err)
	}
	if b.Port <= 0 || b.DirName == "" {
		return nil, errors.New("tenantboot: controller returned an incomplete bootstrap")
	}
	return &b, nil
}

// Load fetches the bootstrap when the controller socket exists. It returns
// (nil, nil) when no controller runs here, so a stand-alone install keeps
// using its own configuration.
func Load(app string) (*Bootstrap, error) {
	if !Available(app) {
		return nil, nil
	}
	return Fetch(SocketPath(app))
}

var current *Bootstrap

// Init loads the bootstrap for app when a controller runs on this host and
// remembers it for Getenv. It returns (nil, nil) on a stand-alone install.
func Init(app string) (*Bootstrap, error) {
	b, err := Load(app)
	if err != nil {
		return nil, err
	}
	current = b
	if b != nil {
		live.Store(b)
		logger.SetTelegramBotToken(func() string { return platformSetting("telegram_bot_token") })
		logger.SetTelegramChatID(func() string { return platformSetting("telegram_chat_id") })
		logger.SetTelegramBaseOverride(func() string { return platformSetting("telegram_api_base") })
	}
	return b, nil
}

var live atomic.Pointer[Bootstrap]

// Watch re-fetches the bootstrap every interval so plan and limit changes
// reach the running process without a restart. A failed refresh keeps the
// last good copy and is logged. It does nothing on a stand-alone install.
func Watch(app string, every time.Duration) {
	if !Available(app) {
		return
	}
	go func() {
		for {
			time.Sleep(every)
			b, err := Fetch(SocketPath(app))
			if err != nil {
				logger.Error("tenantboot: refresh for %s failed, keeping the last limits: %v", app, err)
				continue
			}
			live.Store(b)
		}
	}()
}

// Limit is the plan cap for key. Zero means unlimited, which is also the
// answer on a stand-alone install with no controller.
func Limit(key string) int {
	b := live.Load()
	if b == nil {
		return 0
	}
	return b.Limits[key]
}

// Has reports whether the tenant may use the module key: through its plan, an
// add-on or an operator grant. A stand-alone install, or a tenant with no
// catalog to resolve against, has every module.
func Has(key string) bool {
	b := live.Load()
	if b == nil || b.Features == nil {
		return true
	}
	return b.Features[key]
}

// Plan is the tenant's current plan key, empty on a stand-alone install.
func Plan() string {
	b := live.Load()
	if b == nil {
		return ""
	}
	return b.Plan
}

// Allows reports whether one more of key may be added when used already
// exist: true when the plan has no cap for key or used is below it.
func Allows(key string, used int) bool {
	n := Limit(key)
	return n <= 0 || used < n
}

// LimitError is returned by callers that refuse an action over a plan cap.
type LimitError struct {
	Key   string
	Limit int
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("plan limit reached: %s allows %d", e.Key, e.Limit)
}

// Current is the bootstrap loaded by Init, or nil.
func Current() *Bootstrap { return current }

// Hosted reports whether a controller provisions this process. Operator alerts
// then go to the platform's chat and products must not override them.
func Hosted() bool { return current != nil }

func platformSetting(name string) string {
	b := live.Load()
	if b == nil {
		return ""
	}
	if v, ok := b.Secrets[name]; ok {
		return strings.TrimSpace(v)
	}
	return strings.TrimSpace(b.Settings[name])
}

// Getenv returns the process environment value for name and falls back to the
// controller-provided secret or setting of the same name.
func Getenv(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	if current == nil {
		return ""
	}
	if v, ok := current.Secrets[name]; ok {
		return v
	}
	if name == "ADMIN_EMAIL" && current.Settings[name] == "" {
		return current.AdminEmail
	}
	return current.Settings[name]
}

// Env flattens the bootstrap into process environment names: the secrets
// verbatim, every setting upper-cased with a leading "mailer_" dropped
// (mailer_smtp_host becomes SMTP_HOST), plus PORT, STORE_PORT and
// ADMIN_EMAIL from the identity fields. Empty values are omitted.
func (b *Bootstrap) Env() map[string]string {
	out := make(map[string]string, len(b.Secrets)+len(b.Settings)+3)
	for k, v := range b.Settings {
		if strings.TrimSpace(v) != "" {
			out[strings.ToUpper(strings.TrimPrefix(k, "mailer_"))] = v
		}
	}
	for k, v := range b.Secrets {
		if strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	if b.Port > 0 {
		out["PORT"] = strconv.Itoa(b.Port)
	}
	if b.StorePort > 0 {
		out["STORE_PORT"] = strconv.Itoa(b.StorePort)
	}
	if strings.TrimSpace(b.AdminEmail) != "" {
		out["ADMIN_EMAIL"] = b.AdminEmail
	}
	return out
}

// BypassPayment reports whether the operator switched payments off for this
// tenant (BYPASS_PAYMENT secret), so checkout can create the order and skip the
// payment provider call. For testing order creation only.
func BypassPayment() bool { return Truthy(Getenv("BYPASS_PAYMENT")) }

// Truthy parses an operator on/off flag ("1", "true", "yes", "on"), the one
// definition shared by every product and the controllers.
func Truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func PublicBaseURL() string {
	for _, k := range []string{"APP_URL", "ADMIN_API_URL"} {
		if v := strings.TrimRight(strings.TrimSpace(Getenv(k)), "/"); v != "" {
			return v
		}
	}
	return ""
}

func NormalizeBaseURL(raw string) (string, bool) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false
	}
	return strings.TrimRight(u.String(), "/"), true
}

func CORSAllowedOrigins() []string {
	var out []string
	for _, o := range strings.Split(Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// RequireModule refuses the request with 403 unless the tenant has the module.
func RequireModule(key string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !Has(key) {
			logger.Warn("tenantboot: %s %s refused, module %q is not enabled for this tenant", r.Method, r.URL.Path, key)
			http.Error(w, "module_not_enabled", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}
