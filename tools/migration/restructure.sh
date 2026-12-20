#!/bin/bash
# migrate.sh 결과 위에 브랜치마다 커밋 2개를 얹는다.
#  1) 서비스 폴더의 워크플로 제거 + gateway 워크플로 검사 경로 수정  (이 시점엔 워크플로가 하나도 없다)
#  2) 루트 워크플로와 루트 파일 추가                                  (.github, README, tools 만 건드린다)
# 둘을 나눠 push 하면 어떤 배포도 깨우지 않는다.
set -euo pipefail
cd "$(dirname "$0")"
OUT=out/Expo-Server-V2
python3 gen-workflows.py
for B in develop main; do
  git -C $OUT checkout -q $B
  git -C $OUT rm -r -q $(cd $OUT && ls -d */.github/workflows)
  T=$OUT/gateway/test/deploy-workflow.check.cjs
  grep -q "'../.github/workflows/deploy.yml'" $T
  sed -i '' "s#'../.github/workflows/deploy.yml'#'../../.github/workflows/gateway-deploy.yml'#" $T
  git -C $OUT add -A
  git -C $OUT commit -q -m "chore: 서비스 폴더의 워크플로 제거 (루트로 이전)"
  cp -R root/. $OUT/
  mkdir -p $OUT/tools/migration
  cp repos.txt migrate.sh verify.sh gen-workflows.py restructure.sh check-workflows.sh $OUT/tools/migration/
  git -C $OUT add -A
  git -C $OUT commit -q -m "chore: 루트 워크플로와 루트 파일 추가"
done
git -C $OUT checkout -q main
echo "restructure: done"
