package auth

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"regexp"
	"strings"
	"time"
)

const maxLifetimeSeconds = 900

var (
	errToken = errors.New("invalid access token")
	errKey   = errors.New("jwt.publicKey must be a valid PEM RSA public key")

	// 두 값은 그대로 요청 헤더가 된다. 제어 문자나 비ASCII 가 섞인 값은 없는 것으로 본다.
	userIDPattern = regexp.MustCompile(`^[\x21-\x7e](?:[\x20-\x7e]*[\x21-\x7e])?$`)
	rolePattern   = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
)

// Identity 는 검증된 토큰에서 얻은 신원이다. Role 은 없을 수 있다.
type Identity struct{ UserID, Role string }

// Verifier 는 액세스 토큰을 검증만 한다. 게이트웨이는 토큰을 발급하지 않으므로 서명 함수를 두지 않는다.
type Verifier struct{ key *rsa.PublicKey }

// NewVerifier 는 공개키를 한 번만 읽어 둔다. 오류에 키 내용을 싣지 않는다.
func NewVerifier(publicKeyPEM string) (*Verifier, error) {
	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return nil, errKey
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return &Verifier{key}, nil
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errKey
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errKey
	}
	return &Verifier{key}, nil
}

// Verify 는 RS256 토큰만 받는다. alg 를 고정하지 않으면 `none` 이나 공개키를 비밀로 쓴 HS256 토큰이 통과한다.
// 수명 규칙은 gateway/src/auth/jwt-verify.ts 와 같다.
func (v *Verifier) Verify(token string, now time.Time) (Identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Identity{}, errToken
	}
	// 구조체로 읽으면 encoding/json 이 "ALG" 도 "alg" 로 받아들인다. 이름을 정확히 비교하려고 map 을 쓴다.
	if header := decodeObject(parts[0]); header["alg"] != "RS256" {
		return Identity{}, errToken
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Identity{}, errToken
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(v.key, crypto.SHA256, digest[:], signature) != nil {
		return Identity{}, errToken
	}

	claims := decodeObject(parts[1])
	unix := float64(now.Unix())
	iat, hasIat := claims["iat"].(float64)
	exp, hasExp := claims["exp"].(float64)
	if !hasIat || !hasExp || iat > unix || unix >= exp || exp-iat > maxLifetimeSeconds {
		return Identity{}, errToken
	}
	if raw, present := claims["nbf"]; present {
		if nbf, ok := raw.(float64); !ok || nbf > unix {
			return Identity{}, errToken
		}
	}

	id := Identity{UserID: userID(claims["sub"])}
	if id.UserID == "" {
		return Identity{}, errToken
	}
	if role, ok := claims["role"].(string); ok && rolePattern.MatchString(role) {
		id.Role = role
	}
	return id, nil
}

func userID(sub any) string {
	switch sub := sub.(type) {
	case string:
		if userIDPattern.MatchString(sub) {
			return sub
		}
	case float64:
		if sub == 0 {
			return "0" // JavaScript 는 -0 도 "0" 으로 쓴다
		}
		text, _ := json.Marshal(sub) // 숫자 표기가 JavaScript 의 String(value) 와 같다
		return string(text)
	}
	return ""
}

// decodeObject 는 base64url JSON 객체를 읽는다. 읽을 수 없으면 nil 이다.
func decodeObject(part string) map[string]any {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return nil
	}
	var object map[string]any
	if json.Unmarshal(raw, &object) != nil {
		return nil
	}
	return object
}
