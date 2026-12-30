package upstream

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gateway-go/internal/eureka"
)

const hostC = "10.0.0.3:3"

var c = eureka.Instance{IPAddr: "10.0.0.3", Port: 3, Status: "UP"}

func TestQuarantineSkipsFailedInstance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, log := setup(t, a, b)
		wantHost(t, lb, hostA)
		lb.ConnectFailed(t.Context(), "app", hostA, "refused")
		lb.ConnectFailed(t.Context(), "app", hostA, "refused")
		for range 3 {
			wantHost(t, lb, hostB)
		}
		if got := strings.Count(log.String(), "Excluding"); got != 1 {
			t.Errorf("격리 로그 %d줄, want 1줄: %s", got, log)
		}
		// 다른 앱은 같은 주소라도 따로 센다.
		if got, err := lb.Pick(t.Context(), "other"); got != hostA || err != nil {
			t.Errorf("다른 앱: %q, %v", got, err)
		}

		time.Sleep(quarantineTime)
		f.set(nil, 0, a, b)
		seen := map[string]bool{}
		for range 2 {
			target, _ := lb.Pick(t.Context(), "app")
			seen[target] = true
		}
		if !seen[hostA] {
			t.Error("격리 시간이 지나면 다시 쓴다")
		}
	})
}

// 격리가 끝나도 연결을 확인하기 전에는 한 요청만 보낸다. 모두 보내면 죽은 인스턴스가 사라질 때까지 되풀이해 실패한다.
func TestOneRequestProbesAfterQuarantine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, lb, log := setup(t, a, b)
		probes := func() int { return fill(t, lb, "app", 20)[hostA] }
		lb.ConnectFailed(t.Context(), "app", hostA, "timeout")
		for range 2 {
			time.Sleep(quarantineTime)
			if got := probes(); got != 1 {
				t.Errorf("격리가 끝난 뒤 %d개를 보냈다, want 1개", got)
			}
			time.Sleep(2 * time.Second) // 연결 제한 시간
			lb.ConnectFailed(t.Context(), "app", hostA, "timeout")
			if got := probes(); got != 0 {
				t.Errorf("다시 격리한 뒤 %d개를 보냈다", got)
			}
		}
		if got := strings.Count(log.String(), "Excluding"); got != 3 {
			t.Errorf("격리 로그 %d줄, want 격리마다 1줄", got)
		}

		// 확인하던 요청이 결과 없이 끝나면(떠난 클라이언트) 다음 요청 하나가 이어받는다.
		time.Sleep(quarantineTime)
		probes()
		time.Sleep(probeTime)
		if got := probes(); got != 1 {
			t.Errorf("이어받은 요청 %d개, want 1개", got)
		}
		lb.Connected("app", hostA)
		if got := probes(); got != 10 {
			t.Errorf("살아난 뒤 20개 중 %d개를 보냈다, want 10개", got)
		}
	})
}

func TestQuarantineFailsOpen(t *testing.T) {
	_, lb, _ := setup(t, a, b)
	lb.ConnectFailed(t.Context(), "app", hostA, "timeout")
	lb.ConnectFailed(t.Context(), "app", hostB, "timeout")
	for _, want := range []string{hostA, hostB, hostA} {
		wantHost(t, lb, want)
	}
}

func TestPickOther(t *testing.T) {
	_, lb, _ := setup(t, a, b)
	lb.ConnectFailed(t.Context(), "app", hostA, "refused")
	for range 2 {
		if got, err := lb.PickOther(t.Context(), "app", hostA); got != hostB || err != nil {
			t.Errorf("PickOther = %q, %v", got, err)
		}
	}
	// 남은 인스턴스까지 격리돼 모두 다시 쓰더라도 방금 실패한 곳은 고르지 않는다.
	lb.ConnectFailed(t.Context(), "app", hostB, "refused")
	if got, err := lb.PickOther(t.Context(), "app", hostA); got != hostB || err != nil {
		t.Errorf("모두 격리: %q, %v", got, err)
	}
	_, lb, _ = setup(t, a)
	if got, err := lb.PickOther(t.Context(), "app", hostA); err != ErrNoOther {
		t.Errorf("하나뿐일 때: %q, %v", got, err)
	}
}

func fill(t *testing.T, lb *Balancer, app string, n int) map[string]int {
	t.Helper()
	got := map[string]int{}
	for range n {
		target, err := lb.Pick(t.Context(), app)
		if err != nil {
			t.Fatal(err)
		}
		got[target]++
	}
	return got
}

func TestInFlightLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, log := setup(t, a, b)
		got := fill(t, lb, "app", 2*MaxInFlight)
		if got[hostA] != MaxInFlight || got[hostB] != MaxInFlight {
			t.Errorf("배분 %v", got)
		}
		for range 3 {
			wantErr(t, lb, ErrBusy)
		}
		if got := strings.Count(log.String(), "in flight"); got != 1 {
			t.Errorf("상한 로그 %d줄, want 1줄", got)
		}
		lb.Release(hostB)
		wantHost(t, lb, hostB) // 가득 찬 A 를 건너뛴다
		wantErr(t, lb, ErrBusy)

		// 격리된 인스턴스는 자리가 있어도 쓰지 않는다.
		lb.Release(hostA)
		lb.ConnectFailed(t.Context(), "app", hostA, "refused")
		wantErr(t, lb, ErrBusy)

		// 다른 앱은 영향을 받지 않는다.
		f.set(nil, 0, c)
		if got, err := lb.Pick(t.Context(), "other"); got != hostC || err != nil {
			t.Errorf("다른 앱: %q, %v", got, err)
		}
	})
}

func TestReleaseForgetsIdleInstance(t *testing.T) {
	_, lb, _ := setup(t, a)
	wantHost(t, lb, hostA)
	lb.Release(hostA)
	if len(lb.inFlight) != 0 {
		t.Errorf("쓰지 않는 인스턴스의 기록이 남았다: %v", lb.inFlight)
	}
}
