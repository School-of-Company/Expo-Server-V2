# Git hooks

처음 한 번 실행합니다. Node 서비스에서 `npm install` 이나 `pnpm install` 을 하면 자동으로 설정됩니다.

```bash
git config core.hooksPath .githooks
```

| 훅 | 검사 |
| --- | --- |
| `commit-msg` | `type(scope): 설명` 형식, AI 공동 저자·도구 서명 |
| `pre-commit` | `main`·`develop` 직접 커밋, 시크릿 파일, 충돌 표시, 5MB 넘는 파일, 스테이징된 Node 파일 린트 |
| `pre-push` | 강제 push |

훅은 빠른 확인용이고 최종 검사는 CI 가 합니다. 급할 때는 `--no-verify` 로 건너뛸 수 있습니다.
