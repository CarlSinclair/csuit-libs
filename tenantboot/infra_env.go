package tenantboot

import (
	"fmt"
	"strings"
)

type InfraEnvBinding struct {
	Setting string
	EnvVar  string
}

var RootInstanceEnvBindings = []InfraEnvBinding{
	{"telegram_bot_token", "TELEGRAM_BOT_TOKEN"},
	{"telegram_chat_id", "TELEGRAM_CHAT_ID"},
	{"sentry_dsn", "SENTRY_DSN"},
	{"redis_addr", "REDIS_ADDR"},
	{"redis_db", "REDIS_DB"},
	{"redis_password", "REDIS_PASSWORD"},
	{"platform_app_url", "APP_URL"},
	{"platform_admin_api_url", "ADMIN_API_URL"},
	{"platform_cors_allowed_origins", "CORS_ALLOWED_ORIGINS"},
}

func ApplyInfraEnv(bindings []InfraEnvBinding, settings map[string]string, set func(key, value string) error, unset func(key string)) (int, error) {
	applied := 0
	for _, b := range bindings {
		v := strings.TrimSpace(settings[b.Setting])
		if v == "" {
			if unset != nil {
				unset(b.EnvVar)
			}
			continue
		}
		if err := set(b.EnvVar, v); err != nil {
			return applied, fmt.Errorf("setenv %s: %w", b.EnvVar, err)
		}
		applied++
	}
	return applied, nil
}
