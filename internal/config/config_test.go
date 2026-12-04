package config

import (
	"strings"
	"testing"
	"time"
)

func TestCommandValidationIsScoped(t *testing.T) {
	server := Config{
		DatabaseURL: "postgres://example", BackendBindAddr: "0.0.0.0", BackendPort: 6001,
		MonitorStaleAfter: 90 * time.Second,
	}
	if err := server.ValidateServer(); err != nil {
		t.Fatalf("server validation should not require browser or wework: %v", err)
	}
}

func TestLoadRejectsMalformedTypedValues(t *testing.T) {
	t.Setenv("BACKEND_PORT", "six-thousand")
	t.Setenv("HEADLESS", "treu")

	_, err := Load("testdata/does-not-exist.env")
	if err == nil {
		t.Fatal("expected malformed environment variables to fail")
	}
	if !strings.Contains(err.Error(), "BACKEND_PORT") || !strings.Contains(err.Error(), "HEADLESS") {
		t.Fatalf("error should identify every malformed variable: %v", err)
	}
}

func TestValidateServerAcceptsTailscaleBindAddressAndOrigin(t *testing.T) {
	cfg := Config{
		DatabaseURL:       "postgres://example",
		BackendBindAddr:   "100.80.90.100",
		BackendPort:       6001,
		MonitorStaleAfter: time.Minute,
		CORSAllowedOrigins: []string{
			"http://100.80.90.100:6002",
		},
	}
	if err := cfg.ValidateServer(); err != nil {
		t.Fatalf("tailscale server config should be valid: %v", err)
	}
}

func TestLoadHealthCheckIntervalUsesSeconds(t *testing.T) {
	t.Setenv("HEALTH_CHECK_INTERVAL_SECONDS", "12")

	cfg, err := Load("testdata/does-not-exist.env")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.HealthCheckInterval != 12*time.Second {
		t.Fatalf("expected 12s health check interval, got %s", cfg.HealthCheckInterval)
	}
}

func TestLoadWeworkRelayApp(t *testing.T) {
	t.Setenv("WEWORK_RELAY_APP", "message")

	cfg, err := Load("testdata/does-not-exist.env")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.WeworkRelayApp != "message" {
		t.Fatalf("expected message relay app, got %q", cfg.WeworkRelayApp)
	}
}

func TestLoadWatchedWeiboUserAndInterval(t *testing.T) {
	t.Setenv("TARGET_WEIBO_USER_ID", "1401527553")
	t.Setenv("TARGET_WEIBO_TIME_GAP", "20")
	cfg, err := Load("testdata/does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TargetWeiboUserID != "1401527553" || cfg.TargetWeiboTimeGap != 20*time.Minute {
		t.Fatalf("watched Weibo config = %q, %s", cfg.TargetWeiboUserID, cfg.TargetWeiboTimeGap)
	}
}

func TestWatchedWeiboUserRequiresPositiveInterval(t *testing.T) {
	cfg := Config{TargetWeiboUserID: "1401527553", TargetWeiboTimeGap: 0}
	if err := cfg.ValidateMonitor(); err == nil || !strings.Contains(err.Error(), "TARGET_WEIBO_TIME_GAP") {
		t.Fatalf("expected interval validation error, got %v", err)
	}
}

func TestLoadDefaultsToSixHourPageReloadAndCPUAlertThresholds(t *testing.T) {
	t.Setenv("PAGE_RELOAD_INTERVAL_MINUTES", "")
	t.Setenv("CPU_POWER_ALERT_WATTS", "")
	t.Setenv("CPU_TEMPERATURE_ALERT_CELSIUS", "")

	cfg, err := Load("testdata/does-not-exist.env")
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.PageReloadInterval != 6*time.Hour {
		t.Fatalf("expected 6h page reload interval, got %s", cfg.PageReloadInterval)
	}
	if cfg.CPUPowerAlertWatts != 25 || cfg.CPUTemperatureAlertC != 75 {
		t.Fatalf("unexpected CPU alert thresholds: power=%d temperature=%d", cfg.CPUPowerAlertWatts, cfg.CPUTemperatureAlertC)
	}
}
