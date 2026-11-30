#!/usr/bin/env python3
"""Изменённые строки Go без покрытия тестами — подсказка ревьюерам, не проверка.

    diffcover.py <repo-root> <profile>... > coverage-rN.txt

Изменённые строки — `git diff -U0 HEAD` и новые неотслеживаемые файлы, без
тестов и путей lib.sh consensus_excludes. Профили (unit и интеграционный с
-coverpkg) объединяются: строка покрыта, если её выполнил хоть один тест.
Строка без операторов Go (объявления, комментарии) не учитывается.
"""
import os
import re
import subprocess
import sys
from collections import defaultdict

root, profiles = sys.argv[1], sys.argv[2:]
# gates передаёт consensus_excludes из lib.sh построчно.
EXCLUDES = os.environ.get("CONSENSUS_EXCLUDES", ":(exclude).agents/consensus").split("\n")


def git(*args):
    return subprocess.run(["git", "-C", root, *args], check=True, capture_output=True, text=True).stdout


module = next(l.split()[1] for l in open(os.path.join(root, "go.mod")) if l.startswith("module "))

changed = defaultdict(set)  # файл -> номера изменённых строк
path = None
for line in git("diff", "-U0", "--no-color", "HEAD", "--", "*.go", *EXCLUDES).splitlines():
    if line.startswith("+++ "):
        path = line[6:] if line.startswith("+++ b/") else None
    elif line.startswith("@@") and path:
        m = re.match(r"@@ -\S+ \+(\d+)(?:,(\d+))? @@", line)
        start, count = int(m.group(1)), int(m.group(2) or 1)
        changed[path].update(range(start, start + count))
for path in git("ls-files", "--others", "--exclude-standard", "--", "*.go", *EXCLUDES).splitlines():
    with open(os.path.join(root, path)) as f:
        changed[path].update(range(1, sum(1 for _ in f) + 1))
changed = {p: ls for p, ls in changed.items() if not p.endswith("_test.go") and ls}

blocks = {}  # (файл, sl, el) -> максимальный счётчик среди профилей
for prof in profiles:
    if not os.path.exists(prof):
        continue
    for line in open(prof):
        m = re.match(r"(.+):(\d+)\.\d+,(\d+)\.\d+ \d+ (\d+)$", line.strip())
        if not m:
            continue
        f = m.group(1).removeprefix(module + "/")
        key = (f, int(m.group(2)), int(m.group(3)))
        blocks[key] = max(blocks.get(key, 0), int(m.group(4)))
by_file = defaultdict(list)
for (f, sl, el), n in blocks.items():
    by_file[f].append((sl, el, n))

FUNC = re.compile(r"^func\s+(?:\(\s*\w*\s*\*?\s*([\w.\[\], ]+?)\)\s*)?(\w+)")


def functions(path):
    out = []
    with open(os.path.join(root, path)) as f:
        for i, line in enumerate(f, 1):
            m = FUNC.match(line)
            if m:
                recv = m.group(1)
                out.append((i, f"{recv.split('[')[0].strip()}.{m.group(2)}" if recv else m.group(2)))
    return out


def ranges(lines):
    lines = sorted(lines)
    out, start = [], lines[0]
    for a, b in zip(lines, lines[1:] + [None]):
        if b != a + 1:
            out.append(f"{start}" if start == a else f"{start}-{a}")
            start = b
    return ",".join(out)


report, missing, total_stmt, total_unc = [], [], 0, 0
for path in sorted(changed):
    if path not in by_file:
        missing.append(path)
        continue
    funcs = functions(path)
    per_func = defaultdict(lambda: [0, []])  # имя -> [изменённых строк с операторами, непокрытые]
    for ln in changed[path]:
        hits = [n for sl, el, n in by_file[path] if sl <= ln <= el]
        if not hits:
            continue
        name = next((n for start, n in reversed(funcs) if start <= ln), "<package>")
        per_func[name][0] += 1
        total_stmt += 1
        if max(hits) == 0:
            per_func[name][1].append(ln)
            total_unc += 1
    for name, (stmt, unc) in sorted(per_func.items()):
        if unc:
            report.append(f"{path}  {name}  не покрыто {len(unc)} из {stmt} изменённых строк: {ranges(unc)}")

print(f"Изменённых строк с операторами: {total_stmt}, без покрытия: {total_unc}")
print("Профили: " + ", ".join(os.path.basename(p) for p in profiles if os.path.exists(p)))
print()
print("\n".join(report) if report else "Все изменённые строки с операторами покрыты.")
if missing:
    print("\nНет в профилях покрытия (пакет не тестировался):")
    print("\n".join("  " + p for p in missing))
