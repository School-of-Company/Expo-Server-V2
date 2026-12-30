package redact

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"testing"
)

func TestText(t *testing.T) {
	for _, body := range []string{"phone=010", `{"a":"SECRET"}`, `\`, `\"`, "줄\n\"\x00\xff", ""} {
		if got := Text(fmt.Sprintf("starting with %q; err=%v", body, io.EOF)); got != `starting with "..."; err=EOF` {
			t.Errorf("%q: %s", body, got)
		}
	}
}

func TestError(t *testing.T) {
	err := Error(fmt.Errorf("x: %w", &url.Error{Op: "Get", URL: "http://h/?token=SECRET", Err: fmt.Errorf("malformed HTTP response %q: %w", "SECRET", io.EOF)}))
	if err.Error() != `malformed HTTP response "...": EOF` || !errors.Is(err, io.EOF) {
		t.Error(err)
	}
}
