package secheaders

const TrendsOrigin = "https://trends.carl-sinclair.com"

func (c *Config) AllowTrends() {
	if c == nil || c.CSP == nil {
		return
	}
	if c.CSP.Has("script-src-elem") {
		c.CSP.Add("script-src-elem", TrendsOrigin)
	} else if c.CSP.Has("script-src") {
		c.CSP.Add("script-src", TrendsOrigin)
	}
	if c.CSP.Has("connect-src") {
		c.CSP.Add("connect-src", TrendsOrigin)
	}
}
