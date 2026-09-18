package config

import (
	"os"
	"strings"
)

const (
	EnvDev  = "dev"
	EnvTest = "test"
	EnvProd = "prod"
)

// NormalizeAppEnv collapses common aliases onto the shared APP_ENV values.
// Unknown values are lowercased and kept so callers can still distinguish them.
func NormalizeAppEnv(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "dev", "development":
		return EnvDev
	case "test", "testing":
		return EnvTest
	case "prod", "production", "pro":
		return EnvProd
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// ResolveAppEnv prefers the unprefixed APP_ENV override, then the configured
// value, then development. This is the single source of truth for IsDev/IsTest.
func ResolveAppEnv(configured string) string {
	if env := strings.TrimSpace(os.Getenv("APP_ENV")); env != "" {
		return NormalizeAppEnv(env)
	}
	if normalized := NormalizeAppEnv(configured); normalized != "" {
		return normalized
	}
	return EnvDev
}

func (a App) IsDev() bool {
	return NormalizeAppEnv(a.Env) == EnvDev
}

func (a App) IsTest() bool {
	return NormalizeAppEnv(a.Env) == EnvTest
}

func (a App) IsProd() bool {
	return NormalizeAppEnv(a.Env) == EnvProd
}
