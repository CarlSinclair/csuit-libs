package secheaders

import "testing"

func TestValidateSetting(t *testing.T) {
	good := map[string]string{
		KeyXFrameOptions: "DENY", KeyHSTSMaxAge: "31536000", KeyHSTSPreload: "true",
		KeyXContentTypeOptions: "nosniff", KeyReferrerPolicy: "same-origin",
		KeyPermissionsPolicy: "camera=(self), microphone=()", KeyCSPExtra: `{"img-src":["https://cdn.example.com"]}`,
		KeyCORSOrigins: "https://a.example.com,https://b.example.com", KeyCSP: "default-src 'self'",
	}
	for k, v := range good {
		if err := ValidateSetting(k, v); err != nil {
			t.Errorf("%s=%q rejected: %v", k, v, err)
		}
	}
	bad := map[string]string{
		KeyXFrameOptions: "ALLOW", KeyHSTSMaxAge: "-1", KeyHSTSDisabled: "yes", KeyXContentTypeOptions: "x",
		KeyReferrerPolicy: "nope", KeyPermissionsPolicy: "camera", KeyCSPExtra: `{"bogus":["x"]}`, KeyCORSOrigins: "*",
	}
	for k, v := range bad {
		if err := ValidateSetting(k, v); err == nil {
			t.Errorf("%s=%q accepted", k, v)
		}
	}
	if err := ValidateSetting(KeyXFrameOptions, ""); err != nil {
		t.Errorf("empty must clear: %v", err)
	}
}
