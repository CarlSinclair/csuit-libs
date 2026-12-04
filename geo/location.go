package geo

import (
	"net/http"
	"strings"
)

// RequestLocation returns a human-readable "City, CC" for a request that came
// through Cloudflare, using the CF-IPCity and CF-IPCountry headers. It returns
// an empty string when neither is known, so callers can store NULL or "".
// The IP itself is never returned or stored: location is the audit standard.
type Place struct {
	Country string
	Region  string
	City    string
}

func RequestPlace(r *http.Request) Place {
	if r == nil {
		return Place{}
	}
	country := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
	if country == "XX" || country == "T1" {
		country = ""
	}
	region := strings.TrimSpace(r.Header.Get("CF-Region-Code"))
	if region == "" {
		region = strings.TrimSpace(r.Header.Get("CF-Region"))
	}
	return Place{Country: country, Region: region, City: strings.TrimSpace(r.Header.Get("CF-IPCity"))}
}

func RequestLocation(r *http.Request) string {
	p := RequestPlace(r)
	switch {
	case p.City != "" && p.Country != "":
		return p.City + ", " + p.Country
	case p.City != "":
		return p.City
	}
	return p.Country
}
