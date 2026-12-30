package eureka

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const one = `{"instanceId":"i","app":"A","hostName":"h","ipAddr":"10.0.0.1","status":"UP","port":{"$":8080,"@enabled":"true"},"metadata":{"@class":"x","k":"v"}}`

func newClient(t *testing.T, urls ...string) *Client {
	t.Helper()
	c, err := New(urls, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func app(instances string) string { return `{"application":{"name":"A","instance":` + instances + `}}` }

func TestInstancesParsesResponse(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	c := newClient(t, server.URL+"/eureka/")
	up := Instance{IPAddr: "10.0.0.1", Port: 8080, Status: "UP"}

	for body_, want := range map[string][]Instance{
		app(one):                         {up},
		app("[" + one + "," + one + "]"): {up, up},
		app("[]"):                        {},
		`{"application":{}}`:             {},
		app(strings.Replace(one, `"true"`, `true`, 1)):                           {up},
		app(strings.Replace(one, `"true"`, `"false"`, 1)):                        {{IPAddr: "10.0.0.1", Status: "UP"}},
		app(strings.Replace(one, `,"port":{"$":8080,"@enabled":"true"}`, "", 1)): {{IPAddr: "10.0.0.1", Status: "UP"}},
		app(strings.Replace(one, "8080", "80.5", 1)):                             {{IPAddr: "10.0.0.1", Port: InvalidPort, Status: "UP"}},
		app(strings.Replace(one, "8080", "1e30", 1)):                             {{IPAddr: "10.0.0.1", Port: InvalidPort, Status: "UP"}},
	} {
		body = body_
		got, err := c.Instances(t.Context(), "a")
		if err != nil || !(len(got) == 0 && len(want) == 0) && !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v", body_, got, err)
		}
	}

	// 하나라도 형식이 틀리면 조회 전체가 실패한다(NestJS 의 Eureka 클라이언트와 같다).
	for _, bad := range []string{
		"not json", "null", "[]", "{}", `{"application":null}`, app("null"), app(`"x"`),
		app(strings.Replace(one, `"UP"`, `"WEIRD"`, 1)), app(strings.Replace(one, `"i"`, `""`, 1)), app(strings.Replace(one, `"app":"A",`, "", 1)),
		app(strings.Replace(one, `"hostName":"h",`, "", 1)), app(strings.Replace(one, `"10.0.0.1"`, "1", 1)),
		app(strings.Replace(one, "8080", `"8080"`, 1)), app(strings.Replace(one, `"k":"v"`, `"k":1`, 1)), app(strings.Replace(one, `"metadata"`, `"port2":1,"metadata":1,"x"`, 1)),
	} {
		body = bad
		if got, err := c.Instances(t.Context(), "a"); err == nil {
			t.Errorf("%s: 오류여야 한다, got %+v", bad, got)
		}
	}
}

func TestInstancesRequest(t *testing.T) {
	var path, accept, user, password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, accept = r.URL.EscapedPath(), r.Header.Get("Accept")
		user, password, _ = r.BasicAuth()
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	c := newClient(t, strings.Replace(server.URL, "http://", "http://user:p%40ss@", 1)+"/eureka")
	got, err := c.Instances(t.Context(), "expo-form-server")
	if err != nil || len(got) != 0 {
		t.Errorf("404 는 빈 목록이다: %+v, %v", got, err)
	}
	if path != "/eureka/apps/EXPO-FORM-SERVER" || accept != "application/json" || user != "user" || password != "p@ss" {
		t.Errorf("요청: %q %q %q %q", path, accept, user, password)
	}
}

func TestInstancesFailover(t *testing.T) {
	var mu sync.Mutex // 제한 시간이 지난 요청의 핸들러는 조회가 끝난 뒤에도 돈다
	hits := map[string]int{}
	count := func(name string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[name]
	}
	serve := func(name string, handler http.HandlerFunc) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits[name]++
			mu.Unlock()
			handler(w, r)
		}))
		t.Cleanup(server.Close)
		return server.URL
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
	}
	good := serve("good", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(app(one))) })

	// 5xx 와 무응답이면 다음 서버로 넘어가고, 성공한 서버를 다음에 먼저 쓴다.
	for name, handler := range map[string]http.HandlerFunc{
		"500":  status(500),
		"hang": func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	} {
		c := newClient(t, serve(name, handler), good)
		for range 2 {
			if got, err := c.Instances(t.Context(), "a"); err != nil || len(got) != 1 {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		}
		if got := count(name); got != 1 {
			t.Errorf("%s: 실패한 서버를 %d번 호출했다", name, got)
		}
	}

	// 4xx, 리다이렉트, 형식 오류는 확정된 답이라 넘어가지 않는다.
	before := count("good")
	for name, handler := range map[string]http.HandlerFunc{
		"403":  status(403),
		"302":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, good, http.StatusFound) },
		"text": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("x")) },
	} {
		if _, err := newClient(t, serve(name, handler), good).Instances(t.Context(), "a"); err == nil || count("good") != before {
			t.Errorf("%s: err = %v, 다음 서버 호출 %d번", name, err, count("good")-before)
		}
	}
	if _, err := newClient(t, serve("503", status(503))).Instances(t.Context(), "a"); err == nil {
		t.Error("모든 서버가 5xx 면 오류다")
	}
}

func TestNewRejectsBadServiceURL(t *testing.T) {
	for _, bad := range []string{
		"ftp://secret-pw@h/eureka", "h:8761/eureka", "http://", "http://h/eureka?x=1", "http://h/eureka#x", "http://u:secret-pw@bad host/",
		"http://a/eureka,http://u:secret-pw@b/eureka", "http://a/eureka http://u:secret-pw@b/eureka", "http://a/u:secret-pw@b/eureka",
	} {
		if _, err := New([]string{bad}, time.Second); err == nil || strings.Contains(err.Error(), "secret-pw") {
			t.Errorf("New(%q) err = %v", bad, err)
		}
	}
}

// 기댓값은 Node 26 의 new URL() 이다. 숫자로 끝나는 줄임 IPv4(127.1)만 Go 가 해석하지 못해 더 엄격하다.
func TestNewChecksHostLikeWHATWG(t *testing.T) {
	for raw, want := range map[string]bool{
		" http://h:1/eureka\n": true, "http://A.b/": true, "http://a_b/": true, "http://h:/": true, "http://h:65535/": true, "http://[::1]:8761/": true, "http://10.0.0.1:8761/": true, "http://한글/": true,
		"http://<EUREKA_HOST>:8761/eureka": false, "http://h:65536/": false, "http://a^b/": false, "http://a|b/": false, "http://a%b/": false,
		"http://256.1.1.1/": false, "http://a.09/": false, "http://a.0X1/": false, "http://[::1%25x]/": false, "http://:8761/": false,
	} {
		if _, err := New([]string{raw}, time.Second); (err == nil) != want {
			t.Errorf("New(%q) err = %v, want ok=%v", raw, err, want)
		}
	}
}

func TestNewExplainsPasswordEncoding(t *testing.T) {
	for _, raw := range []string{"http://u:secret^pw@h/eureka", "http://u:secret%zzpw@h/eureka", `http://u:secret"pw@h/eureka`} {
		_, err := New([]string{raw}, time.Second)
		if err == nil || !strings.Contains(err.Error(), "percent-encoded") || strings.Contains(err.Error(), "secret") {
			t.Errorf("New(%q) err = %v", raw, err)
		}
	}
}
