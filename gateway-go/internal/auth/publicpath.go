package auth

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gateway-go/internal/js"
	"gateway-go/internal/request"
)

var (
	// 자리표시자는 메서드 항목의 조각 하나를 통째로 차지한다. `{expoId}` 는 십진수나 UUID, `{type:A|B}` 는 적힌 값만 맞는다.
	// 임의의 단어를 받으면 `POST /application/{expoId}` 가 `POST /application/admin` 까지 연다.
	paramSegment = regexp.MustCompile(`^\{[A-Za-z][A-Za-z0-9]*(?::([A-Za-z0-9_-]+(?:\|[A-Za-z0-9_-]+)*))?\}$`)
	idValue      = regexp.MustCompile(`^(?:[0-9]+|[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})$`)
	methods      = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
)

// PublicPaths 는 토큰 없이 여는 경로 목록이다. 시작할 때 한 번 만든다.
type PublicPaths []publicRule

type publicRule struct {
	method   string // 빈 값이면 모든 메서드에 맞는 접두사 규칙
	prefix   string
	segments []segment
}

type segment struct {
	literal string
	isID    bool
	oneOf   []string
}

func (s segment) match(actual string) bool {
	switch {
	case s.isID:
		return idValue.MatchString(actual)
	case s.oneOf != nil:
		return slices.Contains(s.oneOf, actual)
	}
	return s.literal == actual
}

// CompilePublicPaths 는 설정의 publicPaths 를 읽는다. 항목은 두 가지다.
//   - "/auth": 모든 메서드, 조각 단위 접두사
//   - "POST /auth": 그 메서드와 그 경로만. 하위 경로는 열지 않는다.
//
// 형식이 틀린 항목이 있으면 오류를 돌려준다. 오타가 조용히 무시되면 안 된다.
func CompilePublicPaths(entries []string) (PublicPaths, error) {
	rules := make(PublicPaths, 0, len(entries))
	for i, entry := range entries {
		rule, ok := compileRule(entry)
		if !ok {
			return nil, fmt.Errorf("malformed entry at [%d]", i)
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func compileRule(entry string) (publicRule, bool) {
	if !strings.ContainsFunc(entry, js.IsSpace) {
		return publicRule{prefix: entry}, entry != "" && !strings.ContainsAny(entry, "{}")
	}
	method, path, _ := strings.Cut(entry, " ")
	if !slices.Contains(methods, method) || !strings.HasPrefix(path, "/") || strings.ContainsFunc(path, js.IsSpace) {
		return publicRule{}, false
	}
	rule := publicRule{method: method}
	for part := range strings.SplitSeq(stripTrailingSlash(path), "/") {
		s := segment{literal: part}
		if strings.ContainsAny(part, "{}") {
			param := paramSegment.FindStringSubmatch(part)
			switch {
			case param == nil:
				return publicRule{}, false
			case param[1] == "":
				s = segment{isID: true}
			default:
				s = segment{oneOf: strings.Split(param[1], "|")}
			}
		}
		rule.segments = append(rule.segments, s)
	}
	return rule, true
}

// Match 는 이 요청이 토큰 없이 열리는지 알린다. path 는 request.View 의 Path 다.
// HTTP 메서드는 대소문자를 구별한다. `post` 는 `POST` 규칙에 맞지 않는다.
func (p PublicPaths) Match(method, path string) bool {
	return slices.ContainsFunc(p, func(rule publicRule) bool {
		if rule.method == "" {
			return request.HasPrefix(path, rule.prefix)
		}
		return rule.method == method &&
			slices.EqualFunc(rule.segments, strings.Split(stripTrailingSlash(path), "/"), segment.match)
	})
}

func stripTrailingSlash(path string) string {
	if len(path) > 1 {
		return strings.TrimSuffix(path, "/")
	}
	return path
}
