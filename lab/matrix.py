"""Which answer do real clients see to an upload that a handler has not read to its end, and does the next request work?

python matrix.py servers cases repeats [clients]
servers: base (main), fix (this branch), nethttp, nginx-base, nginx-fix; +perip sets MaxConnsPerIP
cases: status:MiB, as 401:20
"""
import collections, concurrent.futures as cf, json, os, platform, re, shutil, socket, subprocess, sys, tempfile, threading, time

HERE = os.path.dirname(os.path.abspath(__file__)); TMP = tempfile.mkdtemp(); EXE = ".exe" if os.name == "nt" else ""
servers, cases, n = sys.argv[1].split(","), sys.argv[2].split(","), int(sys.argv[3])
clients = sys.argv[4].split(",") if len(sys.argv) > 4 else ["firefox", "chrome", "node-fetch", "node-http", "go", "curl", "httpx", "requests"]
APPS = {"Linux": {"chrome": "google-chrome", "firefox": "firefox"},
        "Darwin": {"chrome": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "firefox": "/Applications/Firefox.app/Contents/MacOS/firefox"},
        "Windows": {"chrome": r"C:\Program Files\Google\Chrome\Application\chrome.exe", "firefox": r"C:\Program Files\Mozilla Firefox\firefox.exe"}}[platform.system()]


def free():
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p


def wait(p):
    for _ in range(100):
        try: socket.create_connection(("127.0.0.1", p), 1).close(); return
        except OSError: time.sleep(.1)
    raise RuntimeError("the server did not start")


def start(name):
    p = free(); front, _, kind = name.rpartition("-") if name.startswith("nginx-") else ("", "", name)
    if kind == "nethttp": cmd = [HERE + "/bin/srv-fix" + EXE, "-std", "-addr", f"127.0.0.1:{p}", "-reports", TMP]
    else: cmd = [HERE + f"/bin/srv-{kind.partition('+')[0]}" + EXE, "-addr", f"127.0.0.1:{p}", "-reports", TMP] + (["-perip", "1000"] if kind.endswith("+perip") else [])
    procs = [subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)]; wait(p)
    if front:
        q, d = free(), tempfile.mkdtemp()
        open(d + "/nginx.conf", "w").write(f"daemon off; pid {d}/pid; error_log {HERE}/bin/{name}.log; events {{}} http {{ access_log off; client_body_temp_path {d}/b; proxy_temp_path {d}/p; fastcgi_temp_path {d}/f; uwsgi_temp_path {d}/u; scgi_temp_path {d}/s; client_max_body_size 0; server {{ listen 127.0.0.1:{q}; location / {{ proxy_pass http://127.0.0.1:{p}; }} }} }}")
        procs.append(subprocess.Popen(["nginx", "-p", d, "-c", d + "/nginx.conf"], stderr=subprocess.DEVNULL)); wait(q); p = q
    return procs, p


ONE_BROWSER = threading.Lock()


def browser(client, name, port, path, mb):
    if not os.environ.get("GITHUB_ACTIONS"): raise RuntimeError("it ends every browser of the machine: run it on a runner only")
    with ONE_BROWSER:
        for attempt in range(3):  # a browser that never opens the page has not uploaded anything
            tag = f"{client}-{name}-{path[1:]}-{mb}-{attempt}".replace("+", "-").replace(".", "-"); rep = f"{TMP}/{tag}.json"; url = f"http://127.0.0.1:{port}/page?n={n}&mb={mb}&path={path}&tag={tag}"; prof = tempfile.mkdtemp()
            cmd = [APPS[client], "--headless=new", "--no-sandbox", "--disable-gpu", "--no-first-run", "--user-data-dir=" + prof, url] if client == "chrome" else [APPS[client], "--headless", "--no-remote", "--profile", prof, url]
            p = subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            opened = until(f"{TMP}/{tag}-open.json", 40); done = opened and until(rep, 120)
            if os.name == "nt": subprocess.run(["taskkill", "/IM", os.path.basename(APPS[client]), "/T", "/F"], capture_output=True)
            else: p.kill()
            if opened: return json.load(open(rep, encoding="utf-8")) if done else {"no report": n}
            print(f"{client}, {name}, {path}, {mb} MiB: the browser did not open the page, started again", flush=True)
    return {"the browser did not start": n}


def until(path, seconds):
    for _ in range(seconds * 10):
        if os.path.exists(path) and os.path.getsize(path): return True
        time.sleep(.1)
    return False


def ask(client, name, port, path, mb):
    base = f"http://127.0.0.1:{port}"
    if client in APPS: return browser(client, name, port, path, mb)
    kind, _, chunked = client.partition("-chunked")
    if kind == "curl":
        got = collections.Counter()
        up = ["-H", "Transfer-Encoding: chunked", "--data-binary", f"@{TMP}/big{mb}.bin"] if _ else ["-F", f"file=@{TMP}/big{mb}.bin"]
        for i in range(n):
            r = subprocess.run(["curl", "-sS", "-w", "\n%{http_code}\n", *up, base + path, "--next", "-sS", "-w", " %{http_code}", base + "/next"], capture_output=True, timeout=90)
            lines, err = r.stdout.decode("utf-8", "replace").strip().split("\n"), re.sub(r"\s+", " ", r.stderr.decode("utf-8", "replace"))
            code = lines[1] if len(lines) > 2 else "000"
            got[(f"{code} {lines[0][:40]}" if code != "000" and "curl: (" not in err else "ERROR " + err[:60]) + " +" + lines[-1].replace("next ", "")] += 1
        return got
    if client.startswith("node-"): cmd = ["node", HERE + "/clients/client.mjs", base, path, mb, str(n), client[5:]]
    elif kind == "go": cmd = [HERE + "/bin/goclient" + EXE, base, path, mb, str(n)] + (["chunked"] if _ else [])
    else: cmd = [sys.executable, HERE + "/clients/client.py", base, path, mb, str(n), client]
    r = subprocess.run(cmd, capture_output=True, timeout=300)
    return json.loads(r.stdout or json.dumps({"harness: " + r.stderr.decode("utf-8", "replace")[-90:]: n}))


sizes = sorted({c.split(":")[1] for c in cases})
for mb in sizes: open(f"{TMP}/big{mb}.bin", "wb").write(b"x" * int(float(mb) * (1 << 20)))
res = {}


def one(name):
    procs, port = start(name)
    try:
        for case in cases:
            status, mb = case.split(":")
            for c in clients:
                try: res[name, case, c] = ask(c, name, port, "/" + status, mb)
                except Exception as e: res[name, case, c] = {f"harness: {type(e).__name__} {e}"[:120]: n}
    finally:
        for p in procs: p.terminate()


with cf.ThreadPoolExecutor(2) as ex: list(ex.map(one, servers))
print(f"{platform.platform()}, {n} uploads each: how many got the answer / how many of the next requests did")
for case in cases:
    status, mb = case.split(":")
    print(f"\n{status} to {mb} MiB" + "".join(f"{s:>14s}" for s in servers))
    for c in clients:
        cell = lambda s: "%d / %d" % (sum(v for k, v in res[s, case, c].items() if k.startswith(status)), sum(v for k, v in res[s, case, c].items() if "+200" in k))
        print(f"{c:>18s}" + "".join(f"{cell(s):>14s}" for s in servers))
print("\nwhat the others saw:")
for (s, case, c), got in sorted(res.items()):
    other = {k: v for k, v in got.items() if not k.startswith(case.split(":")[0]) or "+200" not in k}
    if other: print(f"  {s}, {case}, {c}: {other}")
