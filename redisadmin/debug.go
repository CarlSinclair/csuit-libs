package redisadmin

import (
	"bytes"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

const debugPageKeys = 25

var DebugKeys = []string{
	"redis.debug.title", "redis.debug.status", "redis.debug.connected", "redis.debug.disconnected",
	"redis.debug.prefix", "redis.debug.dbsize", "redis.debug.latency", "redis.debug.col_key",
	"redis.debug.col_type", "redis.debug.col_size", "redis.debug.col_ttl", "redis.debug.empty",
	"redis.debug.more", "redis.debug.end", "redis.debug.error", "redis.debug.no_ttl",
}

var debugFallback = map[string]string{
	"redis.debug.title":        "Redis",
	"redis.debug.status":       "Status",
	"redis.debug.connected":    "Connected",
	"redis.debug.disconnected": "Not connected",
	"redis.debug.prefix":       "Key prefix",
	"redis.debug.dbsize":       "Keys in database",
	"redis.debug.latency":      "Ping",
	"redis.debug.col_key":      "Key",
	"redis.debug.col_type":     "Type",
	"redis.debug.col_size":     "Size",
	"redis.debug.col_ttl":      "TTL",
	"redis.debug.empty":        "No keys",
	"redis.debug.more":         "More",
	"redis.debug.end":          "End of keys",
	"redis.debug.error":        "Redis could not be read. Check the server log.",
	"redis.debug.no_ttl":       "none",
}

type Debug struct {
	Path   string
	T      func(r *http.Request) func(key string, kv ...any) string
	Layout func(w http.ResponseWriter, r *http.Request, title string, body template.HTML)
}

type debugRow struct {
	Name string
	Type string
	Size string
	TTL  string
}

type debugView struct {
	T          func(string) string
	Path       string
	Connected  bool
	Failed     bool
	Prefix     string
	DBSize     int64
	Latency    string
	Rows       []debugRow
	Done       bool
	NextCursor string
}

var debugTpl = template.Must(template.New("redis_debug").Parse(`<div class="card">
<h2>{{call .T "redis.debug.status"}}</h2>
<p>{{if .Connected}}{{call .T "redis.debug.connected"}}{{else}}{{call .T "redis.debug.disconnected"}}{{end}}</p>
{{if .Connected}}<p class="opacity-70">{{call .T "redis.debug.prefix"}}: <code>{{.Prefix}}</code> &bull; {{call .T "redis.debug.dbsize"}}: {{.DBSize}} &bull; {{call .T "redis.debug.latency"}}: {{.Latency}}</p>{{end}}
</div>
{{if .Failed}}<div class="alert alert-error">{{call .T "redis.debug.error"}}</div>{{end}}
{{if .Connected}}<div class="card">
<div class="table-container"><table>
<thead><tr><th>{{call .T "redis.debug.col_key"}}</th><th>{{call .T "redis.debug.col_type"}}</th><th>{{call .T "redis.debug.col_size"}}</th><th>{{call .T "redis.debug.col_ttl"}}</th></tr></thead>
<tbody>
{{range .Rows}}<tr><td><code>{{.Name}}</code></td><td><code>{{.Type}}</code></td><td>{{.Size}}</td><td>{{.TTL}}</td></tr>
{{else}}<tr><td colspan="4" class="text-center opacity-70">{{call .T "redis.debug.empty"}}</td></tr>
{{end}}</tbody>
</table></div>
<div class="flex gap-10 items-center mt-15">
{{if .Done}}<span class="opacity-70">{{call .T "redis.debug.end"}}</span>{{else if not .Failed}}<a class="btn btn-secondary" href="{{.Path}}?cursor={{.NextCursor}}">{{call .T "redis.debug.more"}}</a>{{end}}
</div>
</div>{{end}}`))

func debugTranslator(d Debug, r *http.Request) func(string) string {
	var tr func(key string, kv ...any) string
	if d.T != nil {
		tr = d.T(r)
	}
	return func(key string) string {
		if tr != nil {
			if v := strings.TrimSpace(tr(key)); v != "" && v != key {
				return v
			}
		}
		if v, ok := debugFallback[key]; ok {
			return v
		}
		return key
	}
}

func (d Debug) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := debugTranslator(d, r)
		view := debugView{T: t, Path: d.Path}
		c := redis.Client()
		if c == nil {
			logger.Warn("redis debug page: redis client not connected")
		} else {
			start := time.Now()
			if err := c.Ping(redis.Ctx).Err(); err != nil {
				logger.Error("redis debug page: ping failed: %v", err)
				view.Failed = true
			} else {
				view.Connected = true
				view.Latency = time.Since(start).Round(time.Microsecond).String()
				view.Prefix = redis.CurrentPrefix()
				if n, err := c.DBSize(redis.Ctx).Result(); err != nil {
					logger.Error("redis debug page: dbsize failed: %v", err)
					view.Failed = true
				} else {
					view.DBSize = n
				}
				d.fillKeys(r, &view, t)
			}
		}
		var buf bytes.Buffer
		if err := debugTpl.Execute(&buf, view); err != nil {
			logger.Error("redis debug page: render failed: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		d.Layout(w, r, t("redis.debug.title"), template.HTML(buf.String()))
	}
}

func (d Debug) fillKeys(r *http.Request, view *debugView, t func(string) string) {
	var cursor uint64
	if raw := strings.TrimSpace(r.URL.Query().Get("cursor")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			logger.Warn("redis debug page: invalid cursor %q: %v", raw, err)
			view.Failed = true
			view.Done = true
			return
		}
		cursor = parsed
	}
	pattern := view.Prefix + "*"
	keys, next, _, err := ScanKeysBounded(pattern, cursor, debugPageKeys)
	if err != nil {
		logger.Error("redis debug page: scan failed cursor=%d pattern=%q: %v", cursor, pattern, err)
		view.Failed = true
		view.Done = true
		return
	}
	cl := redis.Client()
	for _, k := range keys {
		row := debugRow{Name: k.Name, Type: k.Type, Size: "-", TTL: t("redis.debug.no_ttl")}
		if k.Size >= 0 {
			row.Size = strconv.FormatInt(k.Size, 10)
		}
		if cl != nil {
			ttl, err := cl.TTL(redis.Ctx, k.Name).Result()
			if err != nil {
				logger.Warn("redis debug page: ttl failed key=%q: %v", k.Name, err)
			} else if ttl > 0 {
				row.TTL = ttl.Round(time.Second).String()
			}
		}
		view.Rows = append(view.Rows, row)
	}
	view.Done = next == 0
	view.NextCursor = strconv.FormatUint(next, 10)
}
