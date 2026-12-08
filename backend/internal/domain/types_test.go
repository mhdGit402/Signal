package domain

import (
	"testing"
	"time"
)

func validLiveConfig() LiveConfig {
	return LiveConfig{
		Exchange:         "binance",
		Symbol:           "BTCUSDT",
		Timeframes:       []string{"1m", "5m", "15m"},
		EntrySensitivity: "regular",
		ExitSensitivity:  "regular",
		RSILength:        10,
		OpenSmoothing:    5,
		CTMALength:       30,
		CTMAType:         "SMA",
		DataMode:         DataModeCandleClose,
		UpperBand:        20,
		UpperExtreme:     30,
		LowerBand:        -20,
		LowerExtreme:     -30,
		Capital:          10000,
		Leverage:         1,
		FeeRate:          0.001,
	}
}

func TestLiveConfigValidation(t *testing.T) {
	cfg := validLiveConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cfg = validLiveConfig()
	cfg.EntrySensitivity = "HIGH"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("entry sensitivity should be normalised: %v", err)
	}
	if cfg.EntrySensitivity != EntrySensitivityHigh {
		t.Fatalf("entrySensitivity=%q want high", cfg.EntrySensitivity)
	}

	cfg = validLiveConfig()
	cfg.ExitSensitivity = "EXTREME"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("exit sensitivity should be normalised: %v", err)
	}
	if cfg.ExitSensitivity != ExitSensitivityExtreme {
		t.Fatalf("exitSensitivity=%q want extreme", cfg.ExitSensitivity)
	}

	cfg = validLiveConfig()
	cfg.ExitSensitivity = "immediate"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown exit sensitivity should be rejected")
	}

	cfg = validLiveConfig()
	cfg.Timeframes = []string{"1m", "1m"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("duplicate timeframes should be rejected")
	}

	cfg = validLiveConfig()
	cfg.Leverage = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("zero leverage should be rejected")
	}

	cfg = validLiveConfig()
	cfg.CTMALength = 1
	if err := cfg.Validate(); err == nil {
		t.Fatal("ctMaLength below 2 should be rejected")
	}
}

func TestBacktestConfigValidation(t *testing.T) {
	cfg := BacktestConfig{
		InitialCapital:   10000,
		Symbol:           "BTCUSDT",
		Exchange:         "binance",
		EntrySensitivity: "Regular",
		ExitSensitivity:  "Regular",
		CapitalMode:      "Compound",
		Timeframe:        "5m",
		Leverage:         3,
		FeeRate:          0.001,
		CTMALength:       30,
		RSILength:        10,
		OpenSmoothing:    5,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid backtest config rejected: %v", err)
	}
	if cfg.Timezone != "UTC" {
		t.Fatalf("timezone=%q want UTC", cfg.Timezone)
	}
	if cfg.EntrySensitivity != EntrySensitivityRegular {
		t.Fatalf("entrySensitivity=%q want regular", cfg.EntrySensitivity)
	}
	if cfg.CapitalMode != CapitalModeCompound {
		t.Fatalf("capitalMode=%q want compound", cfg.CapitalMode)
	}

	cfg.CapitalMode = "independent"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("independent capital mode should validate: %v", err)
	}

	cfg.CapitalMode = "martingale"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unknown capital mode should be rejected")
	}
	cfg.CapitalMode = CapitalModeCompound

	cfg.Timeframe = "30m"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unsupported timeframe should be rejected")
	}

	cfg.Timeframe = "1m"
	cfg.Timezone = "Not/AZone"
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid timezone should be rejected")
	}
}

func TestParseConfigTime(t *testing.T) {
	got, err := ParseConfigTime("2025-01-02T03:04:05", "UTC")
	if err != nil {
		t.Fatalf("ParseConfigTime: %v", err)
	}
	want := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("time=%v want %v", got, want)
	}

	got, err = ParseConfigTime("2025-01-02T03:04:05", "Asia/Tokyo")
	if err != nil {
		t.Fatalf("ParseConfigTime with zone: %v", err)
	}
	if !got.Equal(want.Add(-9 * time.Hour)) {
		t.Fatalf("time=%v want %v", got, want.Add(-9*time.Hour))
	}

	if _, err := ParseConfigTime("", "UTC"); err == nil {
		t.Fatal("empty datetime should fail")
	}
}

func TestTimeframeHelpers(t *testing.T) {
	for _, tf := range SupportedTimeframes {
		if !ValidTimeframe(tf) {
			t.Fatalf("%s should be valid", tf)
		}
		if _, err := TimeframeDuration(tf); err != nil {
			t.Fatalf("%s duration: %v", tf, err)
		}
	}
	if ValidTimeframe("30m") {
		t.Fatal("30m should not be valid")
	}
}
