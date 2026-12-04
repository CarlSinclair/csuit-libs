package validate

import (
	"errors"
	"regexp"
	"strings"
)

var (
	tenantNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,31}$`)
	tenantHostRe = regexp.MustCompile(`^(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+)$`)
)

var reservedTenantNames = map[string]struct{}{
	"root": {}, "admin": {}, "www": {}, "api": {}, "app": {}, "mail": {}, "ftp": {},
	"caddy": {}, "redis": {}, "system": {}, "support": {}, "help": {}, "billing": {},
	"controller": {}, "cpanel": {}, "panel": {}, "dashboard": {}, "staging": {},
	"test": {}, "demo": {}, "static": {}, "stock": {}, "store": {}, "trip": {},
}

func ReserveTenantNames(names ...string) {
	for _, n := range names {
		if n = strings.TrimSpace(strings.ToLower(n)); n != "" {
			reservedTenantNames[n] = struct{}{}
		}
	}
}

// TenantNameFormatValid reports whether name is a valid tenant directory name
// or admin subdomain: 3-32 chars, lowercase letters, digits and hyphens, no
// leading hyphen. It does not consult the reserved list.
func TenantNameFormatValid(name string) bool {
	return tenantNameRe.MatchString(strings.TrimSpace(strings.ToLower(name)))
}

// TenantNameReserved reports whether name collides with platform
// infrastructure or a product route and must never be handed to a tenant.
func TenantNameReserved(name string) bool {
	_, bad := reservedTenantNames[strings.TrimSpace(strings.ToLower(name))]
	return bad
}

// TenantHostFormatValid reports whether host is a syntactically valid public
// hostname. An empty host is valid and means "use the canonical host".
func TenantHostFormatValid(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	return host == "" || tenantHostRe.MatchString(host)
}

// AdminEmailError checks a tenant admin email is present, well formed and not
// oversized.
func AdminEmailError(email string) error {
	email = strings.TrimSpace(email)
	if email == "" {
		return errors.New("admin_email required")
	}
	if len(email) > 254 || !IsValidEmail(email) {
		return errors.New("admin_email must be a valid address")
	}
	return nil
}

// TenantNameError checks one name and words the failure for the given field.
func TenantNameError(field, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New(field + " required")
	}
	if !TenantNameFormatValid(name) {
		return errors.New(field + " must be 3-32 chars: lowercase letters, digits and hyphens, no leading or trailing hyphen")
	}
	if TenantNameReserved(name) {
		return errors.New(field + " is reserved")
	}
	return nil
}

// ProvisioningInputError is the full operator-facing policy check for a new
// tenant: dir name, admin subdomain and admin email.
func ProvisioningInputError(dirName, adminSubdomain, adminEmail string) error {
	if err := TenantNameError("tenant_dir_name", dirName); err != nil {
		return err
	}
	if err := TenantNameError("admin_subdomain", adminSubdomain); err != nil {
		return err
	}
	return AdminEmailError(adminEmail)
}
