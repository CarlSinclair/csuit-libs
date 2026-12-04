package geo

import (
	"net/http"
	"strings"
	"time"
)

const DefaultTimezone = "UTC"

func RequestTimezone(r *http.Request) string {
	if r == nil {
		return ""
	}
	tz := strings.TrimSpace(r.Header.Get("CF-Timezone"))
	if tz == "" {
		return ""
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return ""
	}
	return tz
}

func ClientTimezone(r *http.Request) string {
	if tz := RequestTimezone(r); tz != "" {
		return tz
	}
	return DefaultTimezone
}
