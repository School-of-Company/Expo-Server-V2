#!/usr/bin/env python3
"""서비스별 워크플로(work/<폴더>-rewritten 의 develop)를 루트용으로 변환해 root/.github/workflows/ 에 쓴다.
바꾸는 것: name, 트리거 paths, working-directory, 폴더 접두가 필요한 경로, concurrency group. 그 밖의 내용은 그대로 둔다."""
import re, subprocess, sys, pathlib

HERE = pathlib.Path(__file__).parent
OUT = HERE / "root/.github/workflows"
SHARED = {"assign-pr-author.yml", "close-linked-issues.yml"}   # user 것을 그대로 하나만 둔다
LOCK = {"npm": "package-lock.json", "pnpm": "pnpm-lock.yaml"}

def git(repo, *a):
    return subprocess.run(["git", "-C", str(repo), *a], capture_output=True, text=True, check=True).stdout

def src_branch(rw):
    return "develop" if subprocess.run(["git", "-C", str(rw), "rev-parse", "-q", "--verify", "refs/heads/develop"],
                                       capture_output=True).returncode == 0 else "main"

def indent(s): return len(s) - len(s.lstrip(" "))

def fix_triggers(lines, f):
    """on: 블록의 push / pull_request 에 paths 를 넣는다."""
    out, i = [], 0
    while i < len(lines):
        m = re.match(r"^  (push|pull_request):\s*$", lines[i])
        if not m:
            out.append(lines[i]); i += 1; continue
        kind = m.group(1)
        out.append(lines[i]); i += 1
        block = []
        while i < len(lines) and (lines[i].strip() == "" or indent(lines[i]) >= 4):
            block.append(lines[i]); i += 1
        while block and block[-1].strip() == "":      # 뒤따르는 빈 줄은 블록 밖으로
            block.pop(); i -= 1
        base = [f"{f}/**"] + ([f".github/workflows/{f}-*.yml"] if kind == "pull_request" else [])
        new, j, done = [], 0, False
        while j < len(block):
            pm = re.match(r"^    (paths|paths-ignore):\s*$", block[j])
            if not pm:
                new.append(block[j]); j += 1; continue
            j += 1; items = []
            while j < len(block) and (block[j].strip().startswith("- ") or block[j].strip().startswith("#") or block[j].strip() == ""):
                im = re.match(r"^\s*- [\"']?([^\"'#]+?)[\"']?\s*(#.*)?$", block[j])
                if im: items.append(im.group(1))
                j += 1
            if pm.group(1) == "paths":
                paths = [re.sub(r"^\.github/workflows/", f".github/workflows/{f}-", p) if p.startswith(".github/workflows/")
                         else f"{f}/{p}" for p in items]
            else:
                paths = [f"{f}/**"] + [f"!{f}/{p}" for p in items]
            new.append("    paths:"); new += [f"      - '{p}'" for p in paths]; done = True
        if not done:
            new.append("    paths:"); new += [f"      - '{p}'" for p in base]
        out += new
    return out

def convert(text, f, name):
    lines = text.split("\n")
    lines = fix_triggers(lines, f)
    out, last_uses, in_multi_path, multi_indent, has_top_defaults = [], "", False, 0, any(l.startswith("defaults:") for l in lines)
    prev_top = ""
    for ln in lines:
        s = ln.strip()
        if re.match(r"^[a-z_-]+:", ln): prev_top = ln.split(":")[0]
        if in_multi_path:
            if s and indent(ln) > multi_indent:
                ln = " " * indent(ln) + f"{f}/" + s; out.append(ln); continue
            in_multi_path = False
        m = re.match(r"^(\s*)(- )?uses:\s*(\S+)", ln)
        if m: last_uses = m.group(3)
        elif re.match(r"^\s*- ", ln): last_uses = ""
        if re.match(r"^name:\s*", ln):
            ln = f"name: {f} " + ln.split(":", 1)[1].strip().strip("\"'")
        elif prev_top == "concurrency" and re.match(r"^  group:\s*", ln):
            ln = "  group: " + f"{f}-" + ln.split(":", 1)[1].strip()
        elif re.match(r"^\s*working-directory:\s*\S", ln):
            ln = re.sub(r"(working-directory:\s*)(\S+)", lambda m: f"{m.group(1)}{f}/{m.group(2)}", ln)
        elif re.match(r"^\s*workspaces:\s*\S", ln) and "rust-cache" in last_uses:
            ln = re.sub(r"(workspaces:\s*)(\S+)", lambda m: f"{m.group(1)}{f}/{m.group(2)}", ln)
        elif re.match(r"^\s*workflows:\s*\[", ln):
            ln = re.sub(r"\[(.*)\]", lambda m: "[" + ", ".join(f"{f} {w.strip()}" for w in m.group(1).split(",")) + "]", ln)
        elif (cm := re.match(r"^(\s*)cache:\s*[\"']?(npm|pnpm)[\"']?\s*$", ln)) and "setup-node" in last_uses:
            out.append(ln); ln = f"{cm.group(1)}cache-dependency-path: {f}/{LOCK[cm.group(2)]}"
        elif (pm := re.match(r"^(\s*)path:\s*(.*)$", ln)) and ("upload-artifact" in last_uses or "actions/checkout" in last_uses):
            v = pm.group(2).strip()
            if v == "|": in_multi_path, multi_indent = True, indent(ln)
            elif v and not v.startswith(("${{", "/", "~")): ln = f"{pm.group(1)}path: {f}/{v}"
        ln = re.sub(r"actions/workflows/([\w-]+\.yml)", lambda m: f"actions/workflows/{f}-{m.group(1)}", ln)
        ln = ln.replace("contents/perf/", f"contents/{f}/perf/")
        ln = ln.replace("git diff --name-only", "git diff --relative --name-only")
        out.append(ln)
    return "\n".join(add_step_workdirs(out, f))

def add_step_workdirs(lines, f):
    """checkout 뒤에 오는 run 단계에만 working-directory 를 붙인다.
    checkout 전(또는 checkout 없는 job)에는 폴더가 없어서 붙이면 job 이 시작도 못 한다."""
    out, i, n = [], 0, len(lines)
    in_jobs = seen = job_default = False
    while i < n:
        ln = lines[i]
        if re.match(r"^jobs:\s*$", ln): in_jobs = True
        elif in_jobs and re.match(r"^  [\w-]+:\s*$", ln): seen = job_default = False     # 새 job
        elif in_jobs and re.match(r"^    defaults:\s*$", ln): job_default = True
        m = re.match(r"^(\s{4,})- ", ln) if in_jobs else None
        if not m: out.append(ln); i += 1; continue
        ind = len(m.group(1)); step = [ln]; i += 1
        while i < n and (lines[i].strip() == "" or indent(lines[i]) > ind): step.append(lines[i]); i += 1
        tail = []
        while step and step[-1].strip() == "": tail.append(step.pop())
        keys = [re.sub(r"^- ", "  ", l[ind:]) for l in step]          # '- ' 를 공백으로 바꿔 키 들여쓰기를 맞춘다
        has = lambda k: any(re.match(rf"^  {k}:", l) for l in keys)
        if has("run") and seen and not job_default and not has("working-directory"):
            step.append(" " * (ind + 2) + f"working-directory: {f}")
        # pnpm/action-setup 은 version 이 없으면 루트 package.json 의 packageManager 를 읽는다 → 폴더의 것을 가리킨다
        if any(re.match(r"^  uses:\s*pnpm/action-setup", l) for l in keys) and not any(re.match(r"^\s+(version|package_json_file):", l) for l in keys):
            if not has("with"): step.append(" " * (ind + 2) + "with:")
            step.append(" " * (ind + 4) + f"package_json_file: {f}/package.json")
        if any(re.match(r"^  uses:\s*actions/checkout", l) for l in keys) and not any(re.match(r"^\s+path:", l) for l in keys):
            seen = True
        out += step + tail
    return out

def main():
    for old in OUT.glob("*.yml"):
        if old.name != "ci-ok.yml": old.unlink()
    for row in (HERE / "repos.txt").read_text().split("\n"):
        if not row.strip(): continue
        f, _ = row.split()
        rw = HERE / f"work/{f}-rewritten"; b = src_branch(rw)
        names = [n for n in git(rw, "ls-tree", "--name-only", b, f"{f}/.github/workflows/").split("\n") if n.endswith(".yml")]
        for path in names:
            name = path.rsplit("/", 1)[1]; text = git(rw, "show", f"{b}:{path}")
            if name in SHARED:
                if f == "user": (OUT / name).write_text(text)
                continue
            (OUT / f"{f}-{name}").write_text(convert(text, f, name))
    print("gen-workflows:", len(list(OUT.glob("*.yml"))), "files")

if __name__ == "__main__":
    main()
