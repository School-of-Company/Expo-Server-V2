package config

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
)

const LevelTrace = slog.LevelDebug - 4

// Log 의 Dir 이 있으면 stdout 과 같은 줄을 파일에도 쓴다.
type Log struct {
	Level slog.Level
	Dir   string
}

// ReadLogEnv 는 실패하지 않는다. 다른 환경 변수의 오류도 JSON 으로 남아야 한다.
func ReadLogEnv(lookup func(string) (string, bool), defaultDir string) Log {
	raw, _ := lookup("LOG_LEVEL")
	level, ok := map[string]slog.Level{"trace": LevelTrace, "debug": slog.LevelDebug, "warn": slog.LevelWarn, "error": slog.LevelError}[strings.ToLower(raw)]
	if !ok {
		level = slog.LevelInfo
	}
	profile, ok := lookup("PROFILE")
	if !ok {
		profile, _ = lookup("NODE_ENV")
	}
	if profile != "local" {
		return Log{Level: level}
	}
	dir, _ := lookup("EXPO_LOG_DIR")
	return Log{level, cmp.Or(dir, defaultDir)}
}

func ReadAccessLogEnabled(lookup func(string) (string, bool)) bool {
	value, _ := lookup("HTTP_ACCESS_LOG_ENABLED")
	return strings.ToLower(strings.TrimSpace(value)) != "false"
}

type MetricsBind struct {
	Host string
	Port int
}

// ReadMetricsEnv 는 메트릭을 껐으면 nil 을 돌려준다.
func ReadMetricsEnv(lookup func(string) (string, bool)) (*MetricsBind, error) {
	switch enabled, ok := lookup("METRICS_ENABLED"); {
	case enabled == "false":
		return nil, nil
	case ok && enabled != "true":
		return nil, errors.New("Invalid METRICS_ENABLED: must be true or false")
	}
	bind := &MetricsBind{"127.0.0.1", 9464}
	if host, ok := lookup("METRICS_HOST"); ok {
		if strings.TrimSpace(host) == "" {
			return nil, errors.New("Invalid METRICS_HOST: must not be empty")
		}
		bind.Host = host
	}
	if raw, ok := lookup("METRICS_PORT"); ok {
		port, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("Invalid METRICS_PORT: %q", raw)
		}
		bind.Port = int(port)
	}
	return bind, nil
}

// Tracing 의 Endpoint 가 비어 있으면 span 을 내보내지 않는다.
type Tracing struct {
	Endpoint    string
	Probability float64
}

func ReadTracingEnv(lookup func(string) (string, bool)) (Tracing, error) {
	endpoint, _ := lookup("OTLP_TRACING_ENDPOINT")
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" {
		u, err := url.Parse(endpoint)
		// SDK 는 계정과 쿼리를 말없이 버린다. 비밀이므로 값은 싣지 않는다.
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" {
			return Tracing{}, errors.New("Invalid OTLP_TRACING_ENDPOINT: must be an http(s) URL without credentials or a query")
		}
	}
	raw, _ := lookup("TRACING_SAMPLING_PROBABILITY")
	raw = cmp.Or(strings.TrimSpace(raw), "1.0")
	probability, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(probability >= 0 && probability <= 1) { // NaN 도 거른다
		return Tracing{}, fmt.Errorf("Invalid TRACING_SAMPLING_PROBABILITY: %q (must be 0 to 1)", raw)
	}
	return Tracing{endpoint, probability}, nil
}
