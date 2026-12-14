#!/usr/bin/env python3
"""Fills a running KeptBox of any age through its API, like a person would.

Writes what it did to manifest.json; upgrade_test.go then expects to find all of it.
Usage: seed.py <base url> <manifest path>
"""
import base64, hashlib, json, sys, urllib.error, urllib.request

base, out = sys.argv[1], sys.argv[2]
USER, EMAIL, PASSWORD = "alice", "alice@example.com", "correct horse battery"
cookie = ""


def call(method, path, body=None, headers=None, raw=None):
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    h = {"Accept": "application/json", **(headers or {})}
    if body is not None:
        h["Content-Type"] = "application/json"
    if cookie:
        h["Cookie"] = cookie
    req = urllib.request.Request(base + "/api/v1" + path, data=data, method=method, headers=h)
    try:
        res = urllib.request.urlopen(req)
    except urllib.error.HTTPError as e:
        raise SystemExit(f"{method} {path}: {e.code} {e.read()[:200]}")
    text = res.read()
    return res, (json.loads(text) if text and res.headers.get("Content-Type", "").startswith("application/json") else None)


def maybe(method, path, body):
    """For what an old version may not have yet."""
    try:
        return call(method, path, body)[1]
    except SystemExit as e:
        if ": 404 " in str(e) or ": 405 " in str(e):
            return None
        raise


def b64(s):
    return base64.b64encode(s.encode()).decode()


def upload(parent, name, content, conflict="rename"):
    meta = f"filename {b64(name)},parent_id {b64(parent)},on_conflict {b64(conflict)}"
    res, _ = call("POST", "/uploads", raw=b"", headers={"Tus-Resumable": "1.0.0", "Upload-Length": str(len(content)), "Upload-Metadata": meta})
    node = res.headers.get("Kept-Node-Id")
    if node:
        return node
    loc = res.headers["Location"].replace("/api/v1", "", 1)
    res, _ = call("PATCH", loc, raw=content, headers={"Tus-Resumable": "1.0.0", "Upload-Offset": "0", "Content-Type": "application/offset+octet-stream"})
    return res.headers["Kept-Node-Id"]


def sha(b):
    return hashlib.sha256(b).hexdigest()


call("POST", "/setup", {"username": USER, "email": EMAIL, "password": PASSWORD})
res, _ = call("POST", "/auth/login", {"login": USER, "password": PASSWORD})
cookie = res.headers["Set-Cookie"].split(";")[0]
_, me = call("GET", "/me")
root = me["root_id"]

_, docs = call("POST", f"/nodes/{root}/children", {"name": "Belgeler", "kind": "dir"})
_, deep = call("POST", f"/nodes/{docs['id']}/children", {"name": "Alt klasör ğüş", "kind": "dir"})

files = {
    "özel notlar.txt": ("root", b"bu dosya eski surumden geldi\n"),
    "Belgeler/rapor.txt": (docs["id"], b"rapor ilk hali, " * 50),
    "Belgeler/Alt klasör ğüş/veri.bin": (deep["id"], bytes(range(256)) * 300),
    "Belgeler/bos.txt": (docs["id"], b""),
}
kept = {}
for path, (parent, content) in files.items():
    upload(root if parent == "root" else parent, path.split("/")[-1], content)
    kept[path] = sha(content)

# A file replaced once: the first content must stay as a version.
old = b"surum bir\n"
new = b"surum iki, daha uzun\n"
upload(docs["id"], "surumlu.txt", old)
versioned = upload(docs["id"], "surumlu.txt", new, "replace")
kept["Belgeler/surumlu.txt"] = sha(new)

# A file in the trash.
gone = b"cope atildi\n"
gone_id = upload(root, "silinen.txt", gone)
_, node = call("GET", f"/nodes/{gone_id}")
call("DELETE", f"/nodes/{gone_id}", headers={"If-Match": f'"{node["rev"]}"'})

# A share link.
link_body = b"baglantiyla paylasildi\n"
shared = upload(root, "paylasilan.txt", link_body)
kept["paylasilan.txt"] = sha(link_body)
_, link = call("POST", f"/nodes/{shared}/links", {"allow_download": True, "allow_upload": False})

# An app password, for WebDAV.
app = maybe("POST", "/me/app-passwords", {"name": "laptop"})

# Another account, with a file of its own.
bob = maybe("POST", "/admin/users", {"username": "bob", "email": "bob@example.com", "password": "another good password"})

# Newer things, where the version has them (K309): a favorite, a folder shared with bob, an album with a
# photo in it, a folder left out of Photos. An older version answers 404, 405 or 400, and it is left out.
def has(method, path, body=None):
    try:
        _, j = call(method, path, body)
        return j if j is not None else True
    except SystemExit as e:
        if any(f": {code} " in str(e) for code in (400, 404, 405)):
            return None
        raise


extra = {}
if has("PUT", f"/nodes/{shared}/favorite"):
    extra["favorite"] = "paylasilan.txt"
if bob and has("POST", f"/nodes/{docs['id']}/members", {"username": "bob", "can_add": True, "can_change": False, "can_delete": False}):
    extra["shared_folder"] = {"name": "Belgeler", "with": "bob"}
picture = b"\xff\xd8\xff\xe0 tatilden bir fotograf"
photo = upload(root, "tatil.jpg", picture)
kept["tatil.jpg"] = sha(picture)
album = has("POST", "/albums", {"name": "Tatil", "items": [photo]})
if isinstance(album, dict) and album.get("id"):
    extra["album"] = {"name": "Tatil", "count": 1}
if has("PUT", "/me/excluded/images", {"folders": [deep["id"]]}):
    extra["excluded"] = {"category": "images", "folder": "Alt klasör ğüş"}

json.dump({
    "user": USER, "password": PASSWORD, "files": kept, "extra": extra,
    "versioned": {"path": "Belgeler/surumlu.txt", "old_sha256": sha(old)},
    "trashed": {"name": "silinen.txt", "sha256": sha(gone)},
    "link": {"url": link["url"], "sha256": sha(link_body)},
    "app_password": app and (app.get("password") or app.get("token") or app.get("secret")),
    "second_user": bob and {"user": "bob", "password": "another good password"},
}, open(out, "w"), ensure_ascii=False, indent=1)
print("seeded")
