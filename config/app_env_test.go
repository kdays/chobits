package config

import "testing"

func TestNormalizeAppEnv(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"":            "",
		"dev":         EnvDev,
		"development": EnvDev,
		"DEV":         EnvDev,
		"test":        EnvTest,
		"testing":     EnvTest,
		"prod":        EnvProd,
		"production":  EnvProd,
		"pro":         EnvProd,
		"staging":     "staging",
	}
	for input, want := range cases {
		if got := NormalizeAppEnv(input); got != want {
			t.Fatalf("NormalizeAppEnv(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestResolveAppEnvPrefersAPP_ENV(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	if got := ResolveAppEnv("prod"); got != EnvTest {
		t.Fatalf("ResolveAppEnv() = %q, want %q", got, EnvTest)
	}
}

func TestResolveAppEnvFallsBackToConfiguredThenDev(t *testing.T) {
	t.Setenv("APP_ENV", "")
	if got := ResolveAppEnv("production"); got != EnvProd {
		t.Fatalf("configured env = %q, want %q", got, EnvProd)
	}
	if got := ResolveAppEnv(""); got != EnvDev {
		t.Fatalf("empty env = %q, want %q", got, EnvDev)
	}
}

func TestAppEnvHelpers(t *testing.T) {
	t.Parallel()

	if !(App{Env: "development"}).IsDev() || (App{Env: "development"}).IsTest() {
		t.Fatal("development must be IsDev only")
	}
	if !(App{Env: "testing"}).IsTest() || (App{Env: "testing"}).IsDev() {
		t.Fatal("testing must be IsTest only")
	}
	if !(App{Env: "pro"}).IsProd() || (App{Env: "pro"}).IsDev() || (App{Env: "pro"}).IsTest() {
		t.Fatal("pro must be IsProd only")
	}
}

func TestCommonApplyDefaultsResolvesAPP_ENV(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	cfg := Common{App: App{Env: "prod"}}
	cfg.ApplyDefaults()
	if cfg.App.Env != EnvTest || !cfg.App.IsTest() {
		t.Fatalf("app env = %q, IsTest=%v", cfg.App.Env, cfg.App.IsTest())
	}
}
