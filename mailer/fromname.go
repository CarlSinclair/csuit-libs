package mailer

import (
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

func FromName(app, tenant string, customerFacing bool) string {
	app = strings.TrimSpace(app)
	if !customerFacing {
		return app
	}
	tenant = strings.TrimSpace(tenant)
	if tenant == "" {
		logger.Error("mailer: customer facing mail for %s has no tenant name, sending as %s only", app, app)
		return app
	}
	if strings.EqualFold(tenant, app) {
		return app
	}
	return tenant + " - " + app
}

func IsCustomerRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "", "customer", "student":
		return true
	}
	return false
}
