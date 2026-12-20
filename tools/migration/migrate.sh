#!/bin/bash
# 원본 11개 레포를 히스토리째 out/Expo-Server-V2 로 합친다. 처음부터 다시 만든다(멱등).
# 사용: ./migrate.sh [--offline]   (--offline: work/*.git mirror 를 다시 받지 않는다)
set -euo pipefail
cd "$(dirname "$0")"
OFFLINE=${1:-}
OUT=out/Expo-Server-V2
mkdir -p work
rm -rf out work/*-rewritten

while read folder repo; do
  if [ "$OFFLINE" != --offline ] || [ ! -d work/$repo.git ]; then
    rm -rf work/$repo.git
    git clone -q --mirror https://github.com/School-of-Company/$repo.git work/$repo.git
  fi
  git clone -q --no-local work/$repo.git work/$folder-rewritten
  git -C work/$folder-rewritten filter-repo --quiet --force \
    --to-subdirectory-filter "$folder" \
    --tag-rename "":"$folder/" \
    --message-callback "import re; return re.sub(rb'(?<![\w/])#(\d+)', rb'School-of-Company/$repo#\1', message)"
  echo "rewritten: $folder"
done < repos.txt

git init -q -b main $OUT
git -C $OUT commit -q --allow-empty -m "chore: Expo-Server-V2 시작"
git -C $OUT branch develop
for B in main develop; do
  git -C $OUT checkout -q $B
  while read folder repo; do
    SB=$B; git -C work/$folder-rewritten rev-parse -q --verify refs/heads/$SB >/dev/null || SB=main
    git -C $OUT fetch -q ../../work/$folder-rewritten "refs/heads/$SB" 'refs/tags/*:refs/tags/*'
    git -C $OUT merge -q --allow-unrelated-histories --no-ff \
      -m "chore: $folder 히스토리 이관 (School-of-Company/$repo)" FETCH_HEAD
  done < repos.txt
done
git -C $OUT checkout -q main
echo "migrate: done → $OUT"
