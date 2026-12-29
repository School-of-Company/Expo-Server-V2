package main

import (
	"bytes"
	"encoding/json"
	"log"
	"testing"
)

// net/http 의 Transport 는 표준 log 로 쓴다. 그 줄도 JSON 이어야 수집기가 읽는다.
func TestStandardLogIsJSON(t *testing.T) {
	var out bytes.Buffer
	setupLogger(&out)
	log.Printf("Unsolicited response")
	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil || line["message"] != "Unsolicited response" || line["service"] != "expo-gateway" {
		t.Errorf("%q, %v", out.String(), err)
	}
}
