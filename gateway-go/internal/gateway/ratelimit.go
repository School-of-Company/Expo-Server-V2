package gateway

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/request"
	"gateway-go/internal/respond"
)

// sweepInterval 마다 기간이 지난 IP 의 기록을 지운다.
const sweepInterval = time.Minute

// rateLimit 은 IP 마다 요청 수를 세고 한도를 넘으면 429 로 답한다. auth.Require 보다 먼저여야 서명을 검증하는 비용으로 공격할 수 없다.
func rateLimit(cfg *config.Config, observer *observer, next http.Handler) http.Handler {
	limiters := newLimiters(cfg.RateLimit, observer)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view, now := request.From(r), time.Now()
		key := budget{observer.owner(r, view), clientIP(r, cfg.TrustedProxies, cfg.BFFToken)}
		added := make(http.Header, 6)
		w.(*response).onHeader(func(header http.Header) {
			for name, values := range added {
				if _, exists := header[name]; !exists { // NestJS 처럼 서비스가 보낸 값이 우선한다
					header[name] = values
				}
			}
		})
		for _, l := range limiters {
			if !l.applies(r, view) {
				continue
			}
			remaining, reset, retryAfter := l.hit(key, now)
			if retryAfter > 0 {
				added.Set("Retry-After"+l.suffix, seconds(retryAfter))
				respond.JSON(w, http.StatusTooManyRequests, tooManyRequests)
				return
			}
			added.Set("X-RateLimit-Limit"+l.suffix, strconv.Itoa(l.limit))
			added.Set("X-RateLimit-Remaining"+l.suffix, strconv.Itoa(remaining))
			added.Set("X-RateLimit-Reset"+l.suffix, seconds(reset))
		}
		next.ServeHTTP(w, r)
	})
}

// tooManyRequests 의 필드 순서는 NestJS 의 응답과 같다.
var tooManyRequests = struct {
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
}{http.StatusTooManyRequests, "ThrottlerException: Too Many Requests"}

// seconds 는 올림한다. 내림하면 안내한 시간에 다시 온 클라이언트가 또 막힌다.
func seconds(d time.Duration) string {
	return strconv.FormatInt(int64((d+time.Second-1)/time.Second), 10)
}

// newLimiters 는 기간이 짧은 순서로 돌려준다. 앞의 제한에 막힌 요청은 뒤의 제한에 세지 않으므로 순서도 NestJS 와 같아야 한다.
func newLimiters(limits config.RateLimit, observer *observer) []*limiter {
	limiters := []*limiter{newLimiter("", limits.Default, func(*http.Request, *request.View) bool { return true })}
	add := func(name string, limit *config.Limit, applies func(*http.Request, *request.View) bool) {
		if limit != nil {
			limiters = append(limiters, newLimiter("-"+name, *limit, applies))
		}
	}
	add("sms", limits.SMS, func(r *http.Request, view *request.View) bool {
		// 문서 화면이 /sms/v3/api-docs 를 읽는 것은 문자를 보내지 않는다.
		isDocsFetch := r.Method == http.MethodGet && observer.isDocsSource(view.Path)
		return request.HasPrefix(view.Path, "/sms") && !isDocsFetch
	})
	add("survey", limits.Survey, func(r *http.Request, view *request.View) bool {
		// 제출만 센다. 부스에서 IP 하나를 함께 쓰는 사람들도 설문 화면은 계속 열 수 있어야 한다.
		return r.Method == http.MethodPost && request.HasPrefix(view.Path, "/surveys/answer/public")
	})
	add("participantAuthCode", limits.ParticipantAuthCode, func(r *http.Request, view *request.View) bool {
		return r.Method == http.MethodPost && servicePath(view.Path) == "/participant-auth/code"
	})
	add("signin", limits.Signin, func(r *http.Request, view *request.View) bool {
		return r.Method == http.MethodPost && servicePath(view.Path) == "/auth/signin"
	})
	slices.SortStableFunc(limiters, func(a, b *limiter) int { return cmp.Compare(a.ttl, b.ttl) })
	return limiters
}

// servicePath 는 서비스가 라우팅할 때 보는 경로다. `%73ignin` 이나 `signin;x` 로 한도를 피하지 못하게 한다.
func servicePath(path string) string {
	path, _ = url.PathUnescape(path) // 풀 수 없는 경로는 enter 가 400 으로 답했다
	path, _, _ = strings.Cut(path, ";")
	return strings.TrimRight(path, "/")
}

// budget 은 요청을 따로 세는 단위다. NestJS 는 컨트롤러마다 따로 세므로 상태 확인과 문서 화면은 API 의 한도를 쓰지 않는다.
type budget struct{ owner, ip string }

// limiter 는 IP 마다 최근 ttl 동안의 요청을 센다. 한도를 넘으면 그때부터 ttl 동안 막는다. 계산은 @nestjs/throttler 6.7.1 과 같다.
type limiter struct {
	suffix  string // 헤더 이름의 꼬리. 기본 제한은 비어 있다
	limit   int
	ttl     time.Duration
	applies func(*http.Request, *request.View) bool
	epoch   time.Time

	mu      sync.Mutex
	records map[budget]*record
	sweepAt time.Duration
}

// record 의 시각은 모두 limiter.epoch 부터 흐른 시간이다. time.Time 의 3분의 1 크기다.
type record struct {
	hits         []time.Duration // 센 요청이 빠지는 시각. 오래된 것이 앞이다
	resetAt      time.Duration   // X-RateLimit-Reset 에만 쓴다
	blockedUntil time.Duration   // 0 이면 막은 적이 없다
}

func newLimiter(suffix string, limit config.Limit, applies func(*http.Request, *request.View) bool) *limiter {
	return &limiter{
		suffix: suffix, limit: limit.Limit, ttl: time.Duration(limit.TTLSeconds) * time.Second, applies: applies,
		epoch: time.Now(), records: map[budget]*record{}, sweepAt: sweepInterval,
	}
}

// hit 은 요청 하나를 센다. retryAfter 가 0 보다 크면 막은 요청이다. 막는 동안 온 요청은 세지 않는다.
func (l *limiter) hit(key budget, at time.Time) (remaining int, reset, retryAfter time.Duration) {
	now := at.Sub(l.epoch)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	c := l.records[key]
	if c == nil {
		c = &record{}
		l.records[key] = c
	}
	if c.resetAt <= now {
		c.resetAt = now + l.ttl
	}
	if c.blockedUntil > now {
		return 0, 0, c.blockedUntil - now
	}
	if c.blockedUntil > 0 { // 차단이 끝나면 처음부터 다시 센다
		c.blockedUntil, c.hits = 0, nil
	}
	live := slices.IndexFunc(c.hits, func(expires time.Duration) bool { return expires > now })
	if live < 0 {
		live = len(c.hits)
	}
	c.hits = append(c.hits[live:], now+l.ttl)
	if len(c.hits) > l.limit {
		c.blockedUntil = now + l.ttl
		return 0, 0, l.ttl
	}
	return l.limit - len(c.hits), c.resetAt - now, 0
}

// sweep 은 요청이 올 때 부른다. 고루틴을 두지 않아 멈출 것도 없다.
func (l *limiter) sweep(now time.Duration) {
	if now < l.sweepAt {
		return
	}
	l.sweepAt = now + sweepInterval
	for key, c := range l.records {
		last := max(c.resetAt, c.blockedUntil)
		if n := len(c.hits); n > 0 {
			last = max(last, c.hits[n-1])
		}
		if last <= now {
			delete(l.records, key)
		}
	}
}
