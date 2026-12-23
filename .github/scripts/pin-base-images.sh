#!/usr/bin/env bash
# Dockerfile의 FROM 중 digest가 없는 이미지를 지금 digest로 고정한다(image:tag -> image:tag@sha256:...).
# 처음 한 번 돌리고, 그다음부터는 dependabot이 digest를 갱신한다.
#   .github/scripts/pin-base-images.sh            # 저장소의 Dockerfile 전부
#   .github/scripts/pin-base-images.sh form/Dockerfile
# docker buildx가 있어야 한다.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
if [ "$#" -gt 0 ]; then
  files=("$@")
else
  mapfile -t files < <(git ls-files -- '*Dockerfile')
fi

for file in "${files[@]}"; do
  stages=$(awk 'toupper($1) == "FROM" && toupper($3) == "AS" { print $4 }' "$file")
  images=$(awk 'toupper($1) == "FROM" { print $2 }' "$file" | grep -v '@sha256:' | sort -u || true)
  for image in $images; do
    grep -qxF "$image" <<< "$stages" && continue
    digest=$(docker buildx imagetools inspect "$image" --format '{{.Manifest.Digest}}')
    sed -i.bak -E "s|^(FROM[[:space:]]+)${image//./\\.}([[:space:]]\|$)|\1${image}@${digest}\2|I" "$file"
    rm -f "$file.bak"
    echo "$file: $image@$digest"
  done
done
