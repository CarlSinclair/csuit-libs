package validate

import "testing"

func TestProvisioningInputError(t *testing.T) {
	cases := []struct {
		dir, sub, mail string
		ok             bool
	}{
		{"acme", "acme", "a@b.co", true},
		{"ab", "acme", "a@b.co", false},
		{"-acme", "acme", "a@b.co", false},
		{"admin", "acme", "a@b.co", false},
		{"acme", "www", "a@b.co", false},
		{"acme", "acme", "", false},
		{"acme", "acme", "nope", false},
		{"", "acme", "a@b.co", false},
	}
	for _, c := range cases {
		if err := ProvisioningInputError(c.dir, c.sub, c.mail); (err == nil) != c.ok {
			t.Errorf("%q %q %q: err=%v want ok=%v", c.dir, c.sub, c.mail, err, c.ok)
		}
	}
	if !TenantHostFormatValid("") || !TenantHostFormatValid("a.example.com") || TenantHostFormatValid("nodot") {
		t.Error("host validation")
	}
}

func TestNormalizeTenantName(t *testing.T) {
	for in, want := range map[string]string{
		"Ace": "ace", "  Ace  Store ": "ace-store", "Café d'Or": "cafe-dor", "ace_2": "ace-2", "-a.b-": "a-b", "João & Cia.": "joao-cia", "Straße": "strasse", "!!": "", "ok-name": "ok-name",
	} {
		if got := NormalizeTenantName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
