package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

var (
	testKey, _ = rsa.GenerateKey(rand.Reader, 2048)
	testPEM    = publicPEM(&testKey.PublicKey)
	now        = time.Unix(1_800_000_000, 0)
)

type claims map[string]any

func publicPEM(key any) string {
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func signingInput(header, payload any) string {
	h, _ := json.Marshal(header)
	p, _ := json.Marshal(payload)
	return base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
}

func sign(payload any) string {
	input := signingInput(claims{"alg": "RS256", "typ": "JWT"}, payload)
	digest := sha256.Sum256([]byte(input))
	sig, _ := rsa.SignPKCS1v15(nil, testKey, crypto.SHA256, digest[:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// valid 는 통과하는 클레임에 덮어쓸 값을 합친다. nil 이 아닌 omit 키는 뺀다.
func valid(over claims, omit ...string) claims {
	c := claims{"sub": "user-1", "iat": now.Unix() - 60, "exp": now.Unix() + 840}
	for k, v := range over {
		c[k] = v
	}
	for _, k := range omit {
		delete(c, k)
	}
	return c
}

func newVerifier(t *testing.T) *Verifier {
	t.Helper()
	v, err := NewVerifier(testPEM)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVerifyLifetime(t *testing.T) {
	v, unix := newVerifier(t), now.Unix()
	for name, tc := range map[string]struct {
		claims claims
		ok     bool
	}{
		"정확히 15분":      {valid(nil), true},
		"15분 초과":       {valid(claims{"exp": unix + 841}), false},
		"만료":           {valid(claims{"iat": unix - 900, "exp": unix}), false},
		"미래의 iat":      {valid(claims{"iat": unix + 1}), false},
		"iat 가 지금":     {valid(claims{"iat": unix}), true},
		"iat 없음":       {valid(nil, "iat"), false},
		"exp 없음":       {valid(nil, "exp"), false},
		"iat 가 문자열":    {valid(claims{"iat": "1"}), false},
		"exp 가 null":   {valid(claims{"exp": nil}), false},
		"미래의 nbf":      {valid(claims{"nbf": unix + 1}), false},
		"지난 nbf":       {valid(claims{"nbf": unix}), true},
		"nbf 가 숫자가 아님": {valid(claims{"nbf": nil}), false},
	} {
		if _, err := v.Verify(sign(tc.claims), now); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, tc.ok)
		}
	}
}

func TestVerifyRejectsOtherAlgorithms(t *testing.T) {
	v := newVerifier(t)
	good := sign(valid(nil))
	parts := strings.Split(good, ".")

	hs := signingInput(claims{"alg": "HS256", "typ": "JWT"}, valid(nil))
	mac := hmac.New(sha256.New, []byte(testPEM))
	mac.Write([]byte(hs))

	// RS256 서명은 맞지만 헤더의 alg 이름이 정확히 "alg" 가 아니다.
	upper := signingInput(claims{"ALG": "RS256"}, valid(nil))
	digest := sha256.Sum256([]byte(upper))
	upperSig, _ := rsa.SignPKCS1v15(nil, testKey, crypto.SHA256, digest[:])

	for name, token := range map[string]string{
		"alg none":       signingInput(claims{"alg": "none"}, valid(nil)) + ".",
		"none + 서명":      signingInput(claims{"alg": "none"}, valid(nil)) + "." + parts[2],
		"공개키를 쓴 HS256":   hs + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)),
		"RS512":          signingInput(claims{"alg": "RS512"}, valid(nil)) + "." + parts[2],
		"대문자 ALG":        upper + "." + base64.RawURLEncoding.EncodeToString(upperSig),
		"바뀐 payload":     parts[0] + "." + strings.Split(sign(valid(claims{"sub": "x"})), ".")[1] + "." + parts[2],
		"서명 없음":          parts[0] + "." + parts[1] + ".",
		"조각 2개":          parts[0] + "." + parts[1],
		"조각 4개":          good + ".x",
		"빈 토큰":           "",
		"payload 가 배열":   sign([]int{1}),
		"payload 가 null": sign(nil),
		"앞에 공백":          " " + good,
	} {
		if _, err := v.Verify(token, now); err == nil {
			t.Errorf("%s: 통과하면 안 된다", name)
		}
	}
}

func TestVerifyIdentity(t *testing.T) {
	v := newVerifier(t)
	for name, tc := range map[string]struct {
		claims claims
		want   Identity // UserID "" = 거부
	}{
		"문자열 sub":       {valid(nil), Identity{UserID: "user-1"}},
		"공백이 안에 있는 sub": {valid(claims{"sub": "a b"}), Identity{UserID: "a b"}},
		"숫자 sub":        {valid(claims{"sub": 7}), Identity{UserID: "7"}},
		"소수 sub":        {valid(claims{"sub": 1.5}), Identity{UserID: "1.5"}},
		"큰 숫자 sub":      {valid(claims{"sub": json.Number("1e21")}), Identity{UserID: "1e+21"}},
		"정밀도를 넘는 sub":   {valid(claims{"sub": json.Number("12345678901234567890")}), Identity{UserID: "12345678901234567000"}},
		"음의 0":          {valid(claims{"sub": json.Number("-0")}), Identity{UserID: "0"}},
		"sub 없음":        {valid(nil, "sub"), Identity{}},
		"빈 sub":         {valid(claims{"sub": ""}), Identity{}},
		"bool sub":      {valid(claims{"sub": true}), Identity{}},
		"CRLF sub":      {valid(claims{"sub": "u\r\nX-User-Role: ADMIN"}), Identity{}},
		"끝에 줄바꿈":        {valid(claims{"sub": "user\n"}), Identity{}},
		"NUL sub":       {valid(claims{"sub": "user\x00"}), Identity{}},
		"비ASCII sub":    {valid(claims{"sub": "사용자"}), Identity{}},
		"앞뒤 공백 sub":     {valid(claims{"sub": " u"}), Identity{}},
		"role":          {valid(claims{"role": "ROLE_ADMIN"}), Identity{"user-1", "ROLE_ADMIN"}},
		"ns:role":       {valid(claims{"role": "ns:admin.x-1"}), Identity{"user-1", "ns:admin.x-1"}},
		"안전하지 않은 role":  {valid(claims{"role": "a b"}), Identity{UserID: "user-1"}},
		"role 끝에 줄바꿈":   {valid(claims{"role": "ADMIN\n"}), Identity{UserID: "user-1"}},
		"65자 role":      {valid(claims{"role": strings.Repeat("a", 65)}), Identity{UserID: "user-1"}},
		"배열 role":       {valid(claims{"role": []string{"ADMIN"}}), Identity{UserID: "user-1"}},
		"대소문자가 다른 클레임 이름": {valid(claims{"ROLE": "ADMIN", "SUB": "x"}, "sub"), Identity{}},
	} {
		got, err := v.Verify(sign(tc.claims), now)
		if got != tc.want || (err == nil) != (tc.want.UserID != "") {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, tc.want)
		}
	}
}

func TestNewVerifier(t *testing.T) {
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pkcs1 := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&testKey.PublicKey)}))
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(testKey)}))
	for name, tc := range map[string]struct {
		pem string
		ok  bool
	}{
		"SPKI": {testPEM, true}, "PKCS#1": {pkcs1, true},
		"PEM 아님": {"pem", false}, "EC 키": {publicPEM(&ec.PublicKey), false}, "개인키": {private, false},
	} {
		_, err := NewVerifier(tc.pem)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "BEGIN") {
			t.Errorf("%s: 오류에 키가 들어 있다", name)
		}
	}
}
