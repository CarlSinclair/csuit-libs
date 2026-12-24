package ucp

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/CarlSinclair/csuit-libs/mcpkit"
)

// ToolText is what differs between apps in the MCP checkout tools: what a
// session buys, the fields that describe it and how it is finished.
type ToolText struct {
	Create   string
	Complete string
	Fields   map[string]any
	Required []string
}

// Tools exposes the checkout as MCP tools that run through h, the handler that
// serves Path.
func Tools(h http.Handler, t ToolText) []mcpkit.Tool {
	session := func(suffix string) func(map[string]any) (string, error) {
		return func(args map[string]any) (string, error) {
			id, _ := args["id"].(string)
			if id == "" {
				return "", errors.New("id is required")
			}
			return Path + "/" + url.PathEscape(id) + suffix, nil
		}
	}
	fixed := func(map[string]any) (string, error) { return Path, nil }
	id := map[string]any{"type": "string", "description": "checkout session id"}
	object := func(desc string) map[string]any { return map[string]any{"type": "object", "description": desc} }
	fields := func(extra map[string]any) map[string]any {
		out := map[string]any{"buyer": object("email, and name or first_name and last_name")}
		for k, v := range t.Fields {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	one := map[string]any{"id": id}
	return []mcpkit.Tool{
		{Name: "create_checkout_session", Method: http.MethodPost, Path: fixed, Handler: h, Required: t.Required,
			Description: t.Create + " Opens a Universal Commerce Protocol (UCP) checkout session; prices are computed by the server and the response is signed (ap2.merchant_authorization). Pass ap2.negotiate to require a signed checkout mandate before it can be completed.",
			Properties:  fields(map[string]any{"ap2": object("include negotiate to use the AP2 mandates extension")})},
		{Name: "get_checkout_session", Method: http.MethodGet, Path: session(""), Handler: h, Required: []string{"id"}, Properties: one,
			Description: "Read a UCP checkout session and its present status."},
		{Name: "update_checkout_session", Method: http.MethodPut, Path: session(""), Handler: h, Required: []string{"id"},
			Description: "Change a UCP checkout session. Send every field that describes the purchase again; the buyer is kept when left out.",
			Properties:  fields(one)},
		{Name: "complete_checkout_session", Method: http.MethodPost, Path: session("/complete"), Handler: h, Required: []string{"id"},
			Description: t.Complete + " On an AP2 session pass ap2.checkout_mandate, a signed SD-JWT that proves a person approved this exact checkout.",
			Properties: map[string]any{"id": id, "ap2": object("checkout_mandate and, optionally, payment_mandate"),
				"payment": object("payment.instruments[].credential.token")}},
		{Name: "cancel_checkout_session", Method: http.MethodPost, Path: session("/cancel"), Handler: h, Required: []string{"id"}, Properties: one,
			Description: "Cancel a UCP checkout session that was not completed."},
	}
}
