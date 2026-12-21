#!/usr/bin/env bash
# 릴리스 PR 본문을 만든다: 이번 릴리스에 들어가는 PR 번호의 범위 한 줄.
# 사용: release-notes.sh <base> <head>   (base: main 의 끝, head: develop 의 끝)
# 필요: git 이력 전체(fetch-depth 0), gh 인증(GH_TOKEN), REPO(owner/name).
set -euo pipefail

base=$1
head=$2
repo=${REPO:?Set REPO}

commits=$(git rev-list "$base..$head")
# 머지된 PR 중 이번 범위에 머지 커밋이 들어 있는 것의 번호
numbers=$(gh pr list --repo "$repo" --state merged --base develop --limit 500 --json number,mergeCommit |
  jq -r --arg commits "$commits" '
    ($commits | split("\n")) as $in
    | map(select(.mergeCommit.oid as $oid | $in | index($oid)) | .number) | sort | .[]')

first=$(head -n1 <<< "$numbers")
last=$(tail -n1 <<< "$numbers")
if [ -z "$first" ]; then
  echo "develop 의 변경사항을 기본 브랜치에 병합합니다."
elif [ "$first" = "$last" ]; then
  echo "#$first 의 변경사항을 기본 브랜치에 병합합니다."
else
  echo "#$first ~ #$last 의 변경사항을 기본 브랜치에 병합합니다."
fi
