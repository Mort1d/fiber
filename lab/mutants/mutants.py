"""Breaks each condition of the change in turn and tells which tests notice. Run it in the root of the repository."""
import concurrent.futures as cf, json, os, re, subprocess, sys, tempfile
src = open("request_body.go", encoding="utf-8").read(); tmp = tempfile.mkdtemp()
mutants = {
    "closes a connection that stays open": ("last && b.streamed || !last && !b.fctx.Request.IsBodyStream()", "last && b.streamed"),
    "waits after any streamed answer": ("last && b.streamed || !last && !b.fctx.Request.IsBodyStream()", "!last && !b.fctx.Request.IsBodyStream()"),
    "reads what a streamed answer may still read": ("if last && b.upload != nil && conn", "if b.upload != nil && conn"),
    "takes a streamed refusal for the answer of a handler": ("upload != nil && fctx.Response.IsBodyStream()", "fctx.Response.IsBodyStream()"),
    "waits also if the client is not told": ("!ok || !last {", "!ok {"),
    "waits for a small body, which has arrived": ("if size >= 0 && size <= min(streamedBodyHead, app.server.MaxRequestBodySize) {", "if false {"),
    "takes a small body over the limit for arrived": ("min(streamedBodyHead, app.server.MaxRequestBodySize)", "streamedBodyHead"),
    "waits although all has been read": ("if last && b.upload != nil && conn.SetReadDeadline(start) == nil {", "if false {"),
    "ignores a timeout": ("fctx.LastTimeoutErrorResponse() == nil && !fctx.Hijacked()", "!fctx.Hijacked()"),
    "ignores a hijack": ("fctx.LastTimeoutErrorResponse() == nil && !fctx.Hijacked() &&", "fctx.LastTimeoutErrorResponse() == nil &&"),
    "wraps the handler at every start": ("if sameFunc(handler, app.bodyHook) {", "if false {"),
    "keeps the hook of an earlier start": ("		app.bodyHook = nil // that of", "		// that of"),
}
race = sys.argv[1:] == ["-race"]


def run(item):
    i, (name, (a, b)) = item
    assert src.count(a) == 1, name
    f = os.path.join(tmp, f"{i}.go"); open(f, "w", encoding="utf-8").write(src.replace(a, b))
    o = os.path.join(tmp, f"{i}.json"); json.dump({"Replace": {os.path.abspath("request_body.go"): f}}, open(o, "w"))
    r = subprocess.run(["go", "test", *(["-race"] if race else []), "-overlay", o, ".", "-run", "Test_App_RequestBody", "-count=" + ("5" if race else "1")], capture_output=True, text=True, encoding="utf-8", errors="replace")
    if "build failed" in r.stdout + r.stderr: return name, "BUILD FAILED " + (r.stdout + r.stderr)[:300]
    failed = sorted(set(re.findall(r"^--- FAIL: (\w+)", r.stdout, re.M))) + (["the process ended"] if re.search(r"^panic: ", r.stdout, re.M) else [])
    if r.returncode and not failed: return name, "BUILD FAILED or ended without a result"
    return name, ", ".join(failed) or "NOT NOTICED"


bad = 0
with cf.ThreadPoolExecutor(2) as ex:
    for name, got in ex.map(run, enumerate(mutants.items())):
        print(f"{name}: {got}", flush=True); bad |= got.startswith(("NOT", "BUILD"))
sys.exit(1 if bad and race else 0)
