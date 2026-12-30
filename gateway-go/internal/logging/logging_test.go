package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/config"
)

// parse 는 줄마다 JSON 객체 하나인지 확인한다.
func parse(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for raw := range strings.Lines(out) {
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("JSON 이 아닌 줄 %q: %v", raw, err)
		}
		lines = append(lines, line)
	}
	return lines
}

// ---- json-logger.spec.ts ----

func TestStandardKeys(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, config.LevelTrace)
	logger.Info("started", "module", "Bootstrap")
	logger.With("module", "Poller").Warn("slow")
	logger.Error("no module")
	logger.Log(t.Context(), config.LevelTrace, "detail")
	logger.Debug("debug")

	lines := parse(t, out.String())
	for i, want := range [][3]string{{"INFO", "Bootstrap", "started"}, {"WARN", "Poller", "slow"}, {"ERROR", "app", "no module"}, {"TRACE", "app", "detail"}, {"DEBUG", "app", "debug"}} {
		line := lines[i]
		if line["level"] != want[0] || line["module"] != want[1] || line["message"] != want[2] || line["service"] != "expo-gateway" || len(line) != 5 {
			t.Errorf("%v, want %v", line, want)
		}
		at, _ := line["@timestamp"].(string)
		if parsed, err := time.Parse("2006-01-02T15:04:05.000Z", at); err != nil || time.Since(parsed).Abs() > time.Minute {
			t.Errorf("@timestamp %q: %v", at, err)
		}
	}
	if strings.Count(out.String(), `"module"`) != len(lines) {
		t.Errorf("module 키가 겹친다: %s", out.String())
	}
}

func TestLevelFiltersLines(t *testing.T) {
	var out bytes.Buffer
	New(&out, slog.LevelInfo).Debug("hidden")
	if out.Len() != 0 {
		t.Errorf("%s", out.String())
	}
}

func TestTraceIDComesFromContext(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, slog.LevelInfo).With("module", "Proxy")
	span := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1, 2}, SpanID: trace.SpanID{3}})
	logger.InfoContext(trace.ContextWithSpanContext(context.Background(), span), "inside")
	logger.Info("outside")
	lines := parse(t, out.String())
	if lines[0]["traceId"] != "01020000000000000000000000000000" {
		t.Errorf("%v", lines[0])
	}
	if _, ok := lines[1]["traceId"]; ok {
		t.Errorf("요청 밖의 줄에 traceId 가 있다: %v", lines[1])
	}
}

// 메시지에 든 줄바꿈과 잘못된 바이트로 다른 줄을 만들 수 없다.
func TestMessageCannotForgeALine(t *testing.T) {
	var out bytes.Buffer
	New(&out, slog.LevelInfo).Info("a\r\n{\"level\":\"INFO\"}\xff\u2028", "key", "b\n\xfe")
	if lines := parse(t, out.String()); len(lines) != 1 || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("%q", out.String())
	}
}

func TestMirror(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "expo-gateway", "app.log")
	for _, text := range []string{"one", "two"} { // 다시 시작해도 이어 쓴다
		var out bytes.Buffer
		mirrored, err := Mirror(&out, dir)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = mirrored.Write([]byte(text + "\n"))
		if out.String() != text+"\n" {
			t.Errorf("stdout %q", out.String())
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "one\ntwo\n" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := Mirror(&bytes.Buffer{}, path); err == nil {
		t.Error("폴더를 만들 수 없으면 오류여야 한다")
	}
}
