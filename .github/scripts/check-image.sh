#!/usr/bin/env bash
# 빌드한 이미지를 짧게 띄워, 빌드는 되지만 실행하면 깨지는 문제를 잡는다.
#   .github/scripts/check-image.sh <이미지>
# 확인하는 것:
#   1. 비루트 사용자로 실행된다 (이미지 설정과 실제 컨테이너 안의 uid 둘 다)
#   2. 진입 파일이 이미지에 있다 (java -jar X, node X, 또는 실행 파일)
#   3. 이름이 _DIR 또는 _DIRECTORY로 끝나는 환경변수가 가리키는 폴더에 그 사용자가 쓸 수 있다
# 셸이 없는 이미지(distroless)는 1의 실제 uid 확인과 3을 건너뛴다.
set -euo pipefail

IMAGE=${1:?usage: $0 <image>}
fail() { echo "::error::$IMAGE: $*" >&2; exit 1; }

config=$(docker image inspect --format '{{json .Config}}' "$IMAGE")

# 1. 이미지에 설정된 사용자
user=$(jq -r '.User // ""' <<< "$config")
user=${user%%:*}
case "$user" in
  "" | root | 0) fail "이미지가 root로 실행됩니다 (USER 설정이 없거나 root)" ;;
esac
echo "user: $user"

# 2. 진입 파일
workdir=$(jq -r '.WorkingDir // ""' <<< "$config")
cmd_lines=$(jq -r '((.Entrypoint // []) + (.Cmd // [])) | .[]' <<< "$config")
cmd=()
while IFS= read -r arg; do cmd+=("$arg"); done <<< "$cmd_lines"
# node 공식 이미지는 ENTRYPOINT에 docker-entrypoint.sh를 둔다. 이런 감싸는 스크립트는 건너뛰고 실제 명령을 본다
while [ "${#cmd[@]}" -gt 0 ]; do
  case "$(basename "${cmd[0]}")" in
    docker-entrypoint.sh | tini | dumb-init | --) cmd=("${cmd[@]:1}") ;;
    *) break ;;
  esac
done
[ "${#cmd[@]}" -gt 0 ] || fail "ENTRYPOINT와 CMD가 비어 있습니다"

abs() { case "$1" in /*) echo "$1" ;; *) echo "${workdir:-/}/$1" ;; esac; }
entry=""
case "$(basename "${cmd[0]}")" in
  java)
    for ((i = 1; i < ${#cmd[@]}; i++)); do
      if [ "${cmd[$i]}" = "-jar" ]; then entry=$(abs "${cmd[$((i + 1))]:-}"); break; fi
    done
    [ -n "$entry" ] || fail "java 실행인데 -jar 인자를 찾지 못했습니다"
    ;;
  node)
    target=$(abs "${cmd[1]:-}")
    case "$target" in *.js | *.mjs | *.cjs) entry=$target ;; *) entry=$target.js ;; esac
    ;;
  *)
    if [[ "${cmd[0]}" == /* ]]; then
      entry=${cmd[0]}
    else
      path=$(jq -r '(.Env // [])[] | select(startswith("PATH=")) | ltrimstr("PATH=")' <<< "$config")
      path=${path:-/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin}
      IFS=: read -r -a dirs <<< "$path"
      candidates=()
      for d in "${dirs[@]}"; do candidates+=("$d/${cmd[0]}"); done
    fi
    ;;
esac

container=$(docker create "$IMAGE")
trap 'docker rm -f "$container" > /dev/null 2>&1 || true' EXIT
has_file() { docker cp "$container:$1" - > /dev/null 2>&1; }

if [ -n "$entry" ]; then
  has_file "$entry" || fail "진입 파일이 없습니다: $entry"
else
  for c in "${candidates[@]}"; do
    if has_file "$c"; then entry=$c; break; fi
  done
  [ -n "$entry" ] || fail "실행 파일 ${cmd[0]}을 PATH에서 찾지 못했습니다"
fi
echo "entry: $entry"

# 셸이 없으면 여기까지. /bin이 usr/bin을 가리키는 링크인 이미지도 있어서 파일 복사 대신 실제로 실행해 본다
if ! docker run --rm --entrypoint /bin/sh "$IMAGE" -c true > /dev/null 2>&1; then
  echo "셸이 없는 이미지라 실제 uid와 쓰기 폴더 확인은 건너뜁니다"
  exit 0
fi

# 1. 실제 컨테이너 안의 uid
uid=$(docker run --rm --entrypoint /bin/sh "$IMAGE" -c 'id -u')
[ "$uid" != 0 ] || fail "컨테이너 안에서 uid 0(root)으로 실행됩니다"
echo "uid: $uid"

# 3. 쓰기 폴더
while IFS= read -r dir; do
  [ -n "$dir" ] || continue
  docker run --rm --entrypoint /bin/sh "$IMAGE" -c 'test -d "$1" && test -w "$1"' sh "$dir" \
    || fail "$dir 폴더가 없거나 $user 사용자가 쓸 수 없습니다"
  echo "writable: $dir"
done < <(jq -r '(.Env // [])[] | select(test("^[A-Z0-9_]+_(DIR|DIRECTORY)=")) | sub("^[^=]+="; "")' <<< "$config")

echo "ok: $IMAGE"
