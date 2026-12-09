package caddykit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultConfigURL = "http://127.0.0.1:2019/config/"

var ConfigURL = DefaultConfigURL

var hostsFn = fetchHosts

func Served(host string) (bool, error) {
	hosts, err := hostsFn()
	if err != nil {
		return false, err
	}
	h := strings.ToLower(strings.TrimSpace(host))
	for p := range hosts {
		if matches(p, h) {
			return true, nil
		}
	}
	return false, nil
}

func Hosts() (map[string]bool, error) {
	return hostsFn()
}

func fetchHosts() (map[string]bool, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Get(ConfigURL)
	if err != nil {
		return nil, fmt.Errorf("caddy admin config request: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("caddy admin config read: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("caddy admin config status %d", res.StatusCode)
	}
	var cfg any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("caddy admin config decode: %w", err)
	}
	hosts := map[string]bool{}
	collect(cfg, hosts)
	return hosts, nil
}

func collect(v any, out map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		if m, ok := t["match"].([]any); ok {
			for _, mm := range m {
				mo, ok := mm.(map[string]any)
				if !ok {
					continue
				}
				hl, ok := mo["host"].([]any)
				if !ok {
					continue
				}
				for _, h := range hl {
					if s, ok := h.(string); ok && s != "" {
						out[strings.ToLower(s)] = true
					}
				}
			}
		}
		for _, child := range t {
			collect(child, out)
		}
	case []any:
		for _, child := range t {
			collect(child, out)
		}
	}
}

func matches(pattern, host string) bool {
	if pattern == host {
		return true
	}
	if !strings.HasPrefix(pattern, "*.") {
		return false
	}
	suffix := pattern[1:]
	if !strings.HasSuffix(host, suffix) {
		return false
	}
	label := strings.TrimSuffix(host, suffix)
	return label != "" && !strings.Contains(label, ".")
}
