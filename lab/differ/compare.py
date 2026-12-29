"""Runs two builds of differ four times each and compares the most that a client saw in each case. A reset loses answers at random."""
import collections, re, subprocess, sys


def load(program):
    runs = collections.defaultdict(list); label = {}; case = None
    for _ in range(4):
        out = subprocess.run([program, "-n", "2000"], capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=200)
        if out.returncode: sys.exit(f"{program} ended with {out.returncode}")
        for line in out.stdout.splitlines():
            m = re.match(r"^(\d{5}) (.*)$", line)
            if m: case = m[1]; label[case] = m[2]
            elif line.startswith("      => "):
                parts = re.findall(r'\d{3} "(?:[^"\\]|\\.)*" close=\w+|EOF|reset|open|bad answer|dial', line)
                runs[case].append((tuple(p for p in parts[:-1] if "cut body" not in p), parts[-1], "SLOW" in line))
    return runs, label


main, label = load(sys.argv[1]); fix, _ = load(sys.argv[2])
most = lambda runs: max((r[0] for r in runs), key=len)
count = collections.Counter(); fewer = []
for case in main:
    a, b = most(main[case]), most(fix[case])
    kind = "same" if a == b else "more with the fix" if b[:len(a)] == a else "fewer with the fix" if a[:len(b)] == b else "OTHER ANSWERS"
    count[kind] += 1
    if kind.startswith(("fewer", "OTHER")): fewer.append(case)
    count["all four runs saw the most, main"] += all(r[0] == a for r in main[case]); count["all four runs saw the most, fix"] += all(r[0] == b for r in fix[case])
    count["slow, main"] += any(r[2] for r in main[case]); count["slow, fix"] += any(r[2] for r in fix[case])
print(f"{len(main)} cases, 4 runs each:", dict(sorted(count.items())))
if fewer:
    # by chance or not? these again, 60 times each
    ids = ",".join(str(int(c)) for c in fewer); total = {}
    for name, program in (("main", sys.argv[1]), ("fix", sys.argv[2])):
        text = subprocess.run([program, "-n", "2000", "-only", ids, "-repeat", "60"], capture_output=True, text=True, encoding="utf-8", errors="replace", timeout=300).stdout
        total[name] = len(re.findall(r'\d{3} "(?!cut body)', "\n".join(l for l in text.splitlines() if l.startswith("      => "))))
    print(f"the {len(fewer)} cases with fewer, 60 times each: whole answers in all", total)
    for c in fewer[:5]: print("  ", label[c][:200])
