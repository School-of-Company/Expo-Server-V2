#!/bin/bash
# restructure.sh 뒤의 out/Expo-Server-V2 를 검사한다.
cd "$(dirname "$0")"
OUT=out/Expo-Server-V2
fail=0; bad() { echo "FAIL: $*"; fail=1; }
git -C $OUT rev-parse -q --verify develop:.github/workflows >/dev/null || { echo "FAIL: 루트 워크플로 없음 (restructure.sh 먼저)"; exit 1; }
git -C $OUT checkout -q develop
# a. 문법
actionlint -shellcheck= $OUT/.github/workflows/*.yml || bad "actionlint"
# b~e. 구조 (python)
python3 - "$OUT" repos.txt <<'PY' || fail=1
import sys, yaml, pathlib, collections
out, repos = pathlib.Path(sys.argv[1]), [l.split()[0] for l in open(sys.argv[2]) if l.strip()]
wf = out / ".github/workflows"; ok = True
def bad(m):
    global ok; ok = False; print("FAIL:", m)
groups = collections.Counter()
for p in sorted(wf.glob("*.yml")):
    d = yaml.safe_load(p.read_text()); on = d.get(True) or d.get("on") or {}
    g = (d.get("concurrency") or {}).get("group") if isinstance(d.get("concurrency"), dict) else d.get("concurrency")
    if g: groups[g] += 1
    f = next((r for r in repos if p.name.startswith(r + "-")), None)
    for kind in ("push", "pull_request"):
        t = on.get(kind) if isinstance(on, dict) else None
        if kind in (on or {}) and f:
            paths = (t or {}).get("paths") or []
            # b. 서비스 워크플로는 자기 폴더에만 반응한다
            if not any(x.startswith(f + "/") for x in paths): bad(f"{p.name} {kind}: paths 에 {f}/ 없음")
            if any(not x.lstrip("!").startswith((f + "/", ".github/workflows/" + f + "-")) for x in paths): bad(f"{p.name} {kind}: 다른 폴더 경로 {paths}")
            # c. push 트리거는 .github 변경에 반응하지 않는다 (루트 워크플로 추가 커밋이 배포를 깨우지 않게)
            if kind == "push" and any(".github" in x for x in paths): bad(f"{p.name} push: .github 경로 {paths}")
    if f:
        # d. working-directory
        # checkout 뒤의 run 단계는 폴더 안에서, checkout 전의 run 단계는 폴더 지정 없이 돈다
        for jn, job in (d.get("jobs") or {}).items():
            jwd = ((job.get("defaults") or {}).get("run") or {}).get("working-directory"); seen = False
            for st in job.get("steps") or []:
                if "run" in st:
                    wd = st.get("working-directory") or jwd
                    if seen and not (wd or "").startswith(f): bad(f"{p.name} {jn}: checkout 뒤 run 단계에 working-directory 없음: {st.get('name')}")
                    if not seen and wd: bad(f"{p.name} {jn}: checkout 전 run 단계에 working-directory={wd}")
                if str(st.get("uses", "")).startswith("pnpm/action-setup") and not ({"version", "package_json_file"} & set(st.get("with") or {})):
                    bad(f"{p.name} {jn}: pnpm/action-setup 에 version/package_json_file 없음")
                if str(st.get("uses", "")).startswith("actions/checkout") and "path" not in (st.get("with") or {}): seen = True
        if "defaults" in d: bad(f"{p.name}: 최상위 defaults 가 있음")
        if "deploy" in p.name and "push" in on and (on["push"] or {}).get("branches") != ["main"]: bad(f"{p.name}: push branches")
    elif p.name not in ("ci-ok.yml", "assign-pr-author.yml", "close-linked-issues.yml"): bad(f"{p.name}: 어느 폴더 것인지 모름")
# e. concurrency group 중복 없음
for g, n in groups.items():
    if n > 1: bad(f"concurrency group 중복: {g}")
sys.exit(0 if ok else 1)
PY
for B in main develop; do
  # f. 서비스 폴더에 워크플로가 남아 있지 않다
  left=$(git -C $OUT ls-tree -r --name-only $B | grep -E '^[a-z]+/\.github/workflows/' | wc -l | tr -d ' ')
  [ "$left" = 0 ] || bad "$B: 서비스 폴더 워크플로 $left 개 남음"
  # h. 정리 커밋 2개가 건드린 경로
  a=$(git -C $OUT diff --name-only $B~2 $B~1 | grep -vE '^[a-z]+/\.github/workflows/|^gateway/test/deploy-workflow\.check\.cjs$')
  [ -z "$a" ] || bad "$B: 제거 커밋이 다른 파일을 건드림: $a"
  b=$(git -C $OUT diff --name-only $B~1 $B | grep -vE '^\.github/|^README\.md$|^tools/')
  [ -z "$b" ] || bad "$B: 루트 추가 커밋이 다른 파일을 건드림: $b"
  # i. 제거 커밋 시점에는 루트 워크플로가 없다 (그 상태로 먼저 push 하면 아무 워크플로도 안 돈다)
  git -C $OUT rev-parse -q --verify $B~1:.github >/dev/null && bad "$B~1 에 루트 .github 이 있음"
done
# g. main 과 develop 의 루트 .github 이 같다
[ "$(git -C $OUT rev-parse main:.github)" = "$(git -C $OUT rev-parse develop:.github)" ] || bad "main/develop 의 .github 이 다름"
[ "$(git -C $OUT show develop:README.md)" = "# Expo-Server-V2" ] || bad "README"
[ $fail = 0 ] && echo "check-workflows: OK ($(ls $OUT/.github/workflows | wc -l | tr -d ' ') 워크플로)"
exit $fail
