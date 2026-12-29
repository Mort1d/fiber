"""Breaks each condition of the change in turn and tells which tests notice. Run it in the root of the repository."""
import json, os, re, subprocess, sys, tempfile
src = open("request_body.go", encoding="utf-8").read(); tmp = tempfile.mkdtemp()
mutants = {
    "a connection that stays open is closed": ("	if !last && !b.fctx.Request.IsBodyStream() {\n		return nil\n	}\n", ""),
    "waits also if the client is not told": ("!ok || !last {", "!ok {"),
    "ignores a timeout": ("fctx.LastTimeoutErrorResponse() == nil && !fctx.Hijacked()", "!fctx.Hijacked()"),
    "ignores a hijack": ("fctx.LastTimeoutErrorResponse() == nil && !fctx.Hijacked() &&", "fctx.LastTimeoutErrorResponse() == nil &&"),
    "keeps the hook of an earlier start": ("		app.bodyHook = nil // that of", "		// that of"),
    "waits also if all was read": ("uploadLeft(fctx, upload, size) {", "(uploadLeft(fctx, upload, size) || upload != nil) {"),
}
bad = 0
for i, (name, (a, b)) in enumerate(mutants.items()):
    assert a in src, name
    f = os.path.join(tmp, f"{i}.go"); open(f, "w", encoding="utf-8").write(src.replace(a, b))
    o = os.path.join(tmp, f"{i}.json"); json.dump({"Replace": {os.path.abspath("request_body.go"): f}}, open(o, "w"))
    for race in ([], ["-race"]):
        r = subprocess.run(["go", "test", *race, "-overlay", o, ".", "-run", "Test_App_RequestBody", "-count=1"], capture_output=True, text=True)
        failed = sorted(set(re.findall(r"^--- FAIL: (\w+)", r.stdout, re.M)))
        print(f"{name}{' -race' if race else ''}: {', '.join(failed) or 'NOT NOTICED'}", flush=True)
        if race and not failed: bad = 1
sys.exit(bad)
