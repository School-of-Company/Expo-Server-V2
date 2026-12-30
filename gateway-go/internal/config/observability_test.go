package config

import (
	"log/slog"
	"strings"
	"testing"
)

func lookupIn(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) { value, ok := env[name]; return value, ok }
}

// ---- env.spec.ts 의 readLogEnv, readMetricsBind, readTracingEnv ----

func TestReadLogEnv(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want Log
	}{
		{nil, Log{Level: slog.LevelInfo}},
		{map[string]string{"PROFILE": "local"}, Log{Level: slog.LevelInfo, Dir: "/default"}},
		{map[string]string{"NODE_ENV": "local", "EXPO_LOG_DIR": ""}, Log{Level: slog.LevelInfo, Dir: "/default"}},
		{map[string]string{"PROFILE": "local", "EXPO_LOG_DIR": "/shared"}, Log{Level: slog.LevelInfo, Dir: "/shared"}},
		{map[string]string{"PROFILE": "prod", "NODE_ENV": "local", "EXPO_LOG_DIR": "/shared"}, Log{Level: slog.LevelInfo}},
		{map[string]string{"LOG_LEVEL": "DEBUG"}, Log{Level: slog.LevelDebug}},
		{map[string]string{"LOG_LEVEL": "trace"}, Log{Level: LevelTrace}},
		{map[string]string{"LOG_LEVEL": "loud"}, Log{Level: slog.LevelInfo}},
	} {
		if got := ReadLogEnv(lookupIn(tt.env), "/default"); got != tt.want {
			t.Errorf("%v: %+v, want %+v", tt.env, got, tt.want)
		}
	}
}

func TestReadAccessLogEnabled(t *testing.T) {
	for value, want := range map[string]bool{"": true, "true": true, "0": true, "false": false, " FALSE ": false} {
		if got := ReadAccessLogEnabled(lookupIn(map[string]string{"HTTP_ACCESS_LOG_ENABLED": value})); got != want {
			t.Errorf("%q: %v", value, got)
		}
	}
	if !ReadAccessLogEnabled(lookupIn(nil)) {
		t.Error("없으면 켜져야 한다")
	}
}

func TestReadMetricsEnv(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want *MetricsBind
	}{
		{nil, &MetricsBind{"127.0.0.1", 9464}},
		{map[string]string{"METRICS_HOST": "10.0.0.5", "METRICS_PORT": "9100"}, &MetricsBind{"10.0.0.5", 9100}},
		{map[string]string{"METRICS_PORT": "0"}, &MetricsBind{"127.0.0.1", 0}},
		{map[string]string{"METRICS_ENABLED": "false", "METRICS_PORT": "abc"}, nil}, // 끄면 나머지는 보지 않는다
	} {
		got, err := ReadMetricsEnv(lookupIn(tt.env))
		if err != nil || (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
			t.Errorf("%v: %v %v, want %v", tt.env, got, err, tt.want)
		}
	}
	bad := map[string][]string{"METRICS_PORT": {"", "abc", "-1", "+1", "1.5", "65536", " 9464", "99999999999999999999"}, "METRICS_HOST": {"", "  "}, "METRICS_ENABLED": {"", "TRUE", "no"}}
	for name, values := range bad {
		for _, value := range values {
			if _, err := ReadMetricsEnv(lookupIn(map[string]string{name: value})); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: %v", name, value, err)
			}
		}
	}
}

func TestReadTracingEnv(t *testing.T) {
	for _, tt := range []struct {
		endpoint, probability string
		want                  Tracing
	}{
		{"", "", Tracing{"", 1}},
		{"  ", "  ", Tracing{"", 1}},
		{" http://alloy:4318/v1/traces ", "0.25", Tracing{"http://alloy:4318/v1/traces", 0.25}},
		{"https://alloy/v1/traces", "0", Tracing{"https://alloy/v1/traces", 0}},
	} {
		got, err := ReadTracingEnv(lookupIn(map[string]string{"OTLP_TRACING_ENDPOINT": tt.endpoint, "TRACING_SAMPLING_PROBABILITY": tt.probability}))
		if err != nil || got != tt.want {
			t.Errorf("%q %q: %v %v", tt.endpoint, tt.probability, got, err)
		}
	}
	bad := map[string][]string{"OTLP_TRACING_ENDPOINT": {"alloy:4318", "not a url", "ftp://alloy/v1/traces", "http://", "http://user:SECRET@alloy/v1/traces", "http://SECRET@alloy/v1/traces", "http://alloy/v1/traces?key=SECRET"}, "TRACING_SAMPLING_PROBABILITY": {"-0.1", "1.5", "half", "NaN", "Inf"}}
	for name, values := range bad {
		for _, value := range values {
			if _, err := ReadTracingEnv(lookupIn(map[string]string{name: value})); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("%s=%q: %v", name, value, err)
			}
		}
	}
}
