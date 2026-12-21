#!/usr/bin/env bash
# 릴리스 PR 본문을 만든다: 다음 버전, 배포될 서비스, 주의할 변경, 포함된 PR 목록.
# 사용: release-notes.sh <base> <head> [merged]
#   base: main 의 끝, head: develop 의 끝, merged: 둘을 합친 커밋(PR 의 머지 커밋). 없으면 head 로 비교한다.
# 필요: git 이력 전체(fetch-depth 0), gh 인증(GH_TOKEN), REPO(owner/name).
set -euo pipefail

base=$1
head=$2
repo=${REPO:?Set REPO}

merged=${3:-$head}

# main 이 이번 머지로 실제로 바뀌는 파일
files=$(git diff --name-only "$base" "$merged")
folders=$(grep / <<< "$files" | grep -v '^\.' | cut -d/ -f1 | sort -u || true)

# 다음 버전: 한국 시간 날짜 + 그날의 순번
today=$(TZ=Asia/Seoul date +%Y%m%d)
count=$(git tag --list "v$today.*" | wc -l | tr -d ' ')
echo "다음 버전: \`v$today.$((count + 1))\`"
echo

echo "## 배포되는 서비스"
echo
deploys=""
for folder in $folders; do
  # 배포 워크플로가 있고, 문서가 아닌 파일이 바뀐 폴더만 배포된다
  if [ -f ".github/workflows/$folder-deploy.yml" ] && grep "^$folder/" <<< "$files" | grep -qv '\.md$'; then
    deploys+="$folder "
  fi
done
if [ -n "$deploys" ]; then
  for folder in $deploys; do echo "- $folder"; done
else
  echo "없음"
fi
echo

echo "## 확인할 것"
echo
warned=false
warn() { warned=true; echo "- $1"; }

migrations=$(grep -E '(db/migration/|database/migrations/)' <<< "$files" | cut -d/ -f1 | sort -u | tr '\n' ' ' || true)
[ -n "$migrations" ] && warn "DB 마이그레이션이 포함됩니다: $migrations"
grep -q '^config/' <<< "$files" && warn "config 가 바뀝니다. config 배포가 끝난 뒤 각 서비스를 재시작해야 설정이 반영됩니다."
envs=$(grep -E '(^|/)\.env\.example$' <<< "$files" | cut -d/ -f1 | sort -u | tr '\n' ' ' || true)
[ -n "$envs" ] && warn "환경 변수 예시가 바뀝니다. 서버의 환경 변수를 확인해 주세요: $envs"
grep -qE '^\.github/workflows/.*deploy' <<< "$files" && warn "배포 워크플로가 바뀝니다."
only_main=$(git rev-list --no-merges --count "$head..$base")
[ "$only_main" -gt 0 ] && warn "main 에만 있는 커밋이 ${only_main}개 있습니다. develop 에 먼저 반영해 주세요."
$warned || echo "없음"
echo

echo "## 포함된 변경"
echo
commits=$(git rev-list "$base..$head")
# 머지된 PR 중 이번 범위에 머지 커밋이 들어 있는 것만 고르고, 제목의 [scope] 로 묶는다
gh pr list --repo "$repo" --state merged --base develop --limit 500 \
  --json number,title,author,mergeCommit |
  jq -r --arg commits "$commits" '
    ($commits | split("\n")) as $in
    | map(select(.mergeCommit.oid as $oid | $in | index($oid)))
    | map(. + {scope: ((.title | capture("^\\[(?<s>[^\\]]+)\\]").s) // "기타")})
    | group_by(.scope)[]
    | "### \(.[0].scope)\n\n" + (sort_by(.number) | map("- \(.title | sub("^\\[[^\\]]+\\]\\s*"; "")) (#\(.number), \(.author.login | sub("^app/"; "")))") | join("\n")) + "\n"'
