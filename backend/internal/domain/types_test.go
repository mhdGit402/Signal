package domain

import (
	"testing"
	"time"
)

func validLiveConfig() LiveConfig {
	return LiveConfig{
		Exchange:      "binance",
		Symbol:        "BTCUSDT",
		Timeframes:    []string{"1m", "5m", "15m"},
		Sensitivity:   "regular",
		RSILength:     10,
		OpenSmoothing: 5,
		CTMALength:    30,
		CTMAType:      "SMA",
		DataMode:      DataModeCandleClose,
		UpperBand:     20,
		UpperExtreme:  30,
		LowerBand:     -20,
		LowerExtreme:  -30,
		Capital:       10000,
		Leverage:      1,
		FeeRate:       0.001,
	}
}

func TestLiveConfigValidation(t *testing.T) {
	cfg := validLiveConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cfg = validLiveConfig()
	cfg.Sensitivity = "HIGH"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("sensitivity should be normalised: %v", err)
	}
	if cfg.Sensitivity != SensitivityHigh {
		t.Fatalf("sensitivity=%q want high", cfg.Sensitivity)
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
		InitialCapital: 10000,
		Symbol:         "BTCUSDT",
		Exchange:       "binance",
		Sensitivity:    "Regular",
		Timeframe:      "5m",
		Leverage:       3,
		FeeRate:        0.001,
		CTMALength:     30,
		RSILength:      10,
		OpenSmoothing:  5,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid backtest config rejected: %v", err)
	}
	if cfg.Timezone != "UTC" {
		t.Fatalf("timezone=%q want UTC", cfg.Timezone)
	}
	if cfg.Sensitivity != SensitivityRegular {
		t.Fatalf("sensitivity=%q want regular", cfg.Sensitivity)
	}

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
