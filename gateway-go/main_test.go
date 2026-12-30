package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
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

// net/http 는 유휴 연결에 온 바이트를 그대로 표준 log 에 쓴다. 서비스의 응답 본문이 로그에 남으면 안 된다.
func TestStandardLogDropsResponseBody(t *testing.T) {
	const secret = "phone=01012345678"
	for name, tc := range map[string]struct{ method, answer string }{
		"HEAD 의 본문":            {"HEAD", "HTTP/1.1 200 OK\r\nContent-Length: 17\r\n\r\n" + secret},
		"Content-Length 뒤의 글자": {"GET", "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok" + secret},
		"304 의 본문":             {"GET", "HTTP/1.1 304 Not Modified\r\n\r\n" + secret},
	} {
		t.Run(name, func(t *testing.T) {
			lines := make(chan string, 10)
			setupLogger(writerFunc(func(p []byte) (int, error) { lines <- string(p); return len(p), nil }))
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				_, _ = http.ReadRequest(bufio.NewReader(conn))
				_, _ = io.WriteString(conn, tc.answer)
				_, _ = io.Copy(io.Discard, conn)
			}()
			transport := &http.Transport{}
			defer transport.CloseIdleConnections()
			req, _ := http.NewRequest(tc.method, "http://"+listener.Addr().String(), nil)
			res, err := transport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
			select {
			case raw := <-lines:
				var line map[string]any
				if err := json.Unmarshal([]byte(raw), &line); err != nil || strings.Contains(raw, "0101") || !strings.HasPrefix(line["message"].(string), "Unsolicited response received on idle HTTP channel") || line["level"] != "WARN" {
					t.Errorf("%s %v", raw, err)
				}
			case <-time.After(3 * time.Second):
				t.Error("로그가 없다")
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
