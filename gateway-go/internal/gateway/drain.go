package gateway

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// ShutdownDeadline 은 종료 신호부터 남은 연결(SSE 등)을 강제로 닫을 때까지다. 컨테이너의 종료 대기 시간(Docker 기본 10초)보다 짧아야 한다.
	ShutdownDeadline = 8 * time.Second
	// drainKeepAlive 는 종료 중에 요청이 없는 연결을 닫기 전에 기다리는 시간이다. 신호와 엇갈려 오는 요청과, keep-alive 를 약속받은
	// 클라이언트가 응답 직후 보내는 요청을 처리하려고 0 으로 두지 않는다.
	drainKeepAlive = 100 * time.Millisecond
	// drainRecord 는 강제로 닫은 요청이 기록을 남길 시간이다. 기다리지 않으면 로그가 빠진 채 프로세스가 끝난다.
	drainRecord = 500 * time.Millisecond
)

type drainKey struct{}

// drain 은 서버의 연결을 지켜보다 종료할 때 정리한다. http.Server.Shutdown 은 열린 연결로 온 새 요청을 답 없이 끊어서 쓰지 않는다.
type drain struct {
	mu      sync.Mutex
	active  bool // 종료 중
	open    int
	waiting map[net.Conn]*time.Timer // 요청을 기다리는 연결. 종료 중이 아니면 값이 nil 이다
	empty   chan struct{}            // 종료 중에 연결이 모두 닫히면 닫힌다
}

// Serve 는 stop 이 닫힐 때까지 요청을 받고, 닫히면 새 연결을 거부한 뒤 진행 중인 요청을 끝내고 돌아온다. 최대 ShutdownDeadline 에
// drainRecord 를 더한 시간(8.5초)이 걸린다.
// stop 전에 서버가 멈추면 그 오류를 돌려준다.
func Serve(server *http.Server, listener net.Listener, stop <-chan struct{}, log *slog.Logger) error {
	d := &drain{waiting: map[net.Conn]*time.Timer{}, empty: make(chan struct{})}
	server.ConnState = d.track
	server.BaseContext = func(net.Listener) context.Context { return context.WithValue(context.Background(), drainKey{}, d) }

	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-stop:
	}
	deadline := time.After(ShutdownDeadline)
	_ = listener.Close()
	<-failed // 이미 받은 연결이 모두 track 에 들어온 뒤에 정리를 시작한다
	d.begin()
	select {
	case <-d.empty:
	case <-deadline:
		log.Warn("Connections are still open at the shutdown deadline; closing them", "deadline", ShutdownDeadline.String())
	}
	err := server.Close()
	select {
	case <-d.empty:
	case <-time.After(drainRecord):
	}
	return err
}

func (d *drain) begin() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = true
	for conn := range d.waiting {
		d.expireLater(conn)
	}
	d.closeIfEmpty()
}

// track 은 연결의 상태가 바뀔 때마다 net/http 가 부른다. StateActive 는 핸들러보다 먼저 불린다.
func (d *drain) track(conn net.Conn, state http.ConnState) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if timer := d.waiting[conn]; timer != nil {
		timer.Stop()
	}
	delete(d.waiting, conn)
	switch state {
	case http.StateNew:
		d.open++
		d.waiting[conn] = nil
	case http.StateIdle:
		d.waiting[conn] = nil
		if d.active {
			d.expireLater(conn)
		}
	case http.StateClosed:
		d.open--
		d.closeIfEmpty()
	}
}

// expireLater 는 drainKeepAlive 동안 요청이 오지 않으면 연결을 닫는다. d.mu 를 잡고 부른다.
func (d *drain) expireLater(conn net.Conn) {
	var timer *time.Timer
	timer = time.AfterFunc(drainKeepAlive, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.waiting[conn] == timer {
			_ = conn.Close()
		}
	})
	d.waiting[conn] = timer
}

// closeIfEmpty 는 d.mu 를 잡고 부른다. 종료 중에는 새 연결이 없어 0 이 된 뒤에 다시 늘지 않는다.
func (d *drain) closeIfEmpty() {
	if d.active && d.open == 0 {
		close(d.empty)
	}
}

// draining 은 이 요청을 받은 서버가 종료 중인지 알린다.
func draining(r *http.Request) bool {
	d, _ := r.Context().Value(drainKey{}).(*drain)
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active
}
