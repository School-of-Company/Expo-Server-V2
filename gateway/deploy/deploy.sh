#!/usr/bin/env bash
# 게이트웨이 Blue-Green 배포. 상태 확인은 컨테이너 밖에서 /health로 하므로 게이트웨이의 언어와 상관없이 쓴다.
#   deploy.sh deploy <image>   대기 게이트웨이를 새 이미지로 바꾸고, 정상이면 요청을 넘긴다
#   deploy.sh rollback         요청을 대기 게이트웨이(이전 버전)로 되돌린다
#   deploy.sh status           요청을 받는 게이트웨이와 두 이미지를 출력한다
set -euo pipefail
cd "$(dirname "$0")"

export STATE_DIR="${STATE_DIR:-$PWD/state}"
HEALTH_TIMEOUT="${HEALTH_TIMEOUT:-60}" # 이 시간(초) 안에 정상이 되지 않으면 실패
HEALTHY_CHECKS="${HEALTHY_CHECKS:-10}" # 1초 간격으로 연속 성공해야 하는 횟수. 떴다가 곧 죽는 버전을 거른다
IMAGES="$STATE_DIR/images.env"
UPSTREAM="$STATE_DIR/upstream.conf"

log() { echo "[gateway] $*"; }
fail() { echo "[gateway] $*" >&2; exit 1; }
dc() { docker compose --env-file "$IMAGES" "$@"; }
address() { [ "$1" = blue ] && echo 172.30.132.11 || echo 172.30.132.12; }
other() { [ "$1" = blue ] && echo green || echo blue; }
active() { sed -n 's/^# active: //p' "$UPSTREAM"; }
image_of() { sed -n "s/^$(echo "$1" | tr '[:lower:]' '[:upper:]')_IMAGE=//p" "$IMAGES"; }

write_images() { # write_images <blue> <green>
  printf 'BLUE_IMAGE=%s\nGREEN_IMAGE=%s\n' "$1" "$2" > "$IMAGES.tmp"
  mv "$IMAGES.tmp" "$IMAGES"
}
set_image() { # set_image <color> <image>
  if [ "$1" = blue ]; then write_images "$2" "$(image_of green)"; else write_images "$(image_of blue)" "$2"; fi
}
write_upstream() { # write_upstream <요청을 받을 color> [대기 color]
  {
    echo "# active: $1"
    echo "server $(address "$1"):3000 max_fails=1 fail_timeout=10s;"
    [ -z "${2:-}" ] || echo "server $(address "$2"):3000 backup;"
  } > "$UPSTREAM.tmp"
  mv "$UPSTREAM.tmp" "$UPSTREAM"
}
apply_upstream() { # apply_upstream <요청을 받을 color> [대기 color]. 실패하면 이전 설정으로 되돌린다
  cp "$UPSTREAM" "$UPSTREAM.old"
  write_upstream "$@"
  if dc exec -T nginx nginx -t -q && dc exec -T nginx nginx -s reload 2>/dev/null; then return 0; fi
  mv "$UPSTREAM.old" "$UPSTREAM"
  fail "Nginx 설정을 바꾸지 못했습니다. 요청은 계속 $(active) 게이트웨이가 받습니다"
}

check() { dc exec -T nginx wget -q -T 2 -O /dev/null "http://$(address "$1"):3000/health" 2>/dev/null; }
wait_healthy() { # wait_healthy <color> <연속 성공 횟수>
  local ok=0 end=$((SECONDS + HEALTH_TIMEOUT))
  while [ "$SECONDS" -lt "$end" ]; do
    if check "$1"; then ok=$((ok + 1)); else ok=0; fi
    [ "$ok" -ge "$2" ] && return 0
    sleep 1
  done
  return 1
}

switch_to() { # switch_to <color>
  local from; from="$(active)"
  apply_upstream "$1" "$(other "$1")"
  log "요청을 받는 게이트웨이: $from -> $1 ($(image_of "$1"))"
}

first_deploy() {
  # images.env는 2대가 모두 정상일 때만 만든다. 그 전에 실패하거나 멈추면 다음 deploy가 첫 배포를 처음부터 다시 한다
  local IMAGES="$IMAGES.first"
  write_images "$1" "$1"
  write_upstream blue green
  if ! { dc up -d && wait_healthy blue 1 && wait_healthy green 1; }; then
    dc logs --tail 20 blue green >&2 || true
    dc down || true
    fail "첫 배포 실패. 원인을 고친 뒤 다시 배포하세요"
  fi
  mv "$IMAGES" "$STATE_DIR/images.env"
  log "첫 배포 완료. 요청을 받는 게이트웨이: blue ($1)"
}

deploy() {
  local image=$1 current idle previous
  [ -f "$IMAGES" ] || { first_deploy "$image"; return; }
  current="$(active)"
  idle="$(other "$current")"
  # 받는 쪽이 죽었으면 지금 요청은 대기 게이트웨이가 받고 있다. 그것을 교체하면 서비스가 멈춘다
  check "$current" || fail "요청을 받는 게이트웨이($current)가 정상이 아니라 배포하지 않았습니다. rollback으로 $idle 게이트웨이에 넘긴 뒤 다시 배포하세요"
  previous="$(image_of "$idle")"
  log "대기 게이트웨이($idle)를 새 이미지로 바꿉니다: $image"
  # 교체하는 동안 대기 게이트웨이를 뺀다. Nginx는 받는 쪽에서 오류가 한 번 나면 최대 10초 동안
  # 대기 쪽으로 요청을 보내므로, 빼지 않으면 요청을 받고 있는 게이트웨이를 교체할 수 있다
  apply_upstream "$current"
  sleep 1
  set_image "$idle" "$image"
  if dc up -d --no-deps --force-recreate "$idle" && wait_healthy "$idle" "$HEALTHY_CHECKS"; then
    switch_to "$idle"
    return
  fi
  dc logs --tail 20 "$idle" >&2 || true
  set_image "$idle" "$previous"
  if dc up -d --no-deps "$idle" && wait_healthy "$idle" 1; then
    apply_upstream "$current" "$idle"
  else
    log "대기 게이트웨이($idle)를 되살리지 못했습니다. 지금은 $current 한 대로 실행합니다" >&2
  fi
  fail "새 버전이 정상이 아니라 전환하지 않았습니다. 요청은 계속 $current 게이트웨이가 받습니다. $idle 이미지는 되돌렸습니다: $previous"
}

rollback() {
  local idle; idle="$(other "$(active)")"
  check "$idle" || fail "대기 게이트웨이($idle)가 정상이 아니라 되돌리지 않았습니다"
  switch_to "$idle"
}

command="${1:-}"
case "$command" in
  deploy) [ -n "${2:-}" ] || fail "이미지를 지정하세요: deploy.sh deploy <image>" ;;
  rollback | status) [ -f "$IMAGES" ] || fail "아직 배포한 적이 없습니다" ;;
  *) sed -n '3,5s/^# *//p' "$0" >&2; exit 2 ;;
esac
if [ "$command" = status ]; then
  echo "active: $(active)"; cat "$IMAGES"; exit 0
fi

mkdir -p "$STATE_DIR"
# macOS에는 flock이 없어서 폴더 만들기로 잠근다
mkdir "$STATE_DIR/lock" 2>/dev/null || fail "다른 배포가 진행 중입니다. 아니라면 $STATE_DIR/lock 폴더를 지우세요"
trap 'rmdir "$STATE_DIR/lock"' EXIT
"$command" "${@:2}"
