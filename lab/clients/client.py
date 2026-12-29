# python client.py base path MiB repeats requests|httpx|requests-chunked|httpx-chunked
import collections, json, sys
base, path, mb, n = sys.argv[1], sys.argv[2], float(sys.argv[3]), int(sys.argv[4])
kind, _, chunked = sys.argv[5].partition("-")
lib = __import__(kind)
data, got = b"x" * int(mb * (1 << 20)), collections.Counter()
parts = lambda: (data[i:i + 65536] for i in range(0, len(data), 65536))
session = lib.Session() if kind == "requests" else lib.Client()
for _ in range(n):
    try:
        if chunked: r = session.post(base + path, **{"data" if kind == "requests" else "content": parts()}, timeout=60)
        else: r = session.post(base + path, files={"file": ("big.bin", data)}, timeout=60)
        k = f"{r.status_code} {r.text[:40]}"
    except Exception as e:
        k = "ERROR " + type(e).__name__
    try: k += f" +{session.get(base + '/next', timeout=60).status_code}"
    except Exception as e: k += " +ERROR " + type(e).__name__
    got[k] += 1
print(json.dumps(got))
