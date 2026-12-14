package mailer

import "testing"

func TestFromName(t *testing.T) {
	cases := []struct {
		app, tenant string
		customer    bool
		want        string
	}{
		{"CSkill", "Acme School", true, "Acme School - CSkill"},
		{"CSkill", "Acme School", false, "CSkill"},
		{"CSkill", "", true, "CSkill"},
		{"CSkill", " cskill ", true, "CSkill"},
		{"CTime", "  Studio X ", true, "Studio X - CTime"},
	}
	for _, c := range cases {
		if got := FromName(c.app, c.tenant, c.customer); got != c.want {
			t.Errorf("FromName(%q,%q,%v)=%q want %q", c.app, c.tenant, c.customer, got, c.want)
		}
	}
}

func TestIsCustomerRole(t *testing.T) {
	for role, want := range map[string]bool{"": true, "customer": true, " Student ": true, "admin": false, "staff": false, "provider": false} {
		if got := IsCustomerRole(role); got != want {
			t.Errorf("IsCustomerRole(%q)=%v want %v", role, got, want)
		}
	}
}
