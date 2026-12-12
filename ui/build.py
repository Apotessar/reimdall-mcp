#!/usr/bin/env python3
"""Builds the UI text index of a REI3 feature release from its source (www/langs, www/comps,
www/scripts.js): every caption key with its texts in all languages, the components that show it,
their routes and the menu path to reach them. Output: packages/ui/rei3-<fr>.json (read by begriff_suchen).
Usage: python3 ui/build.py 3.13 --rei3 <REI3 source dir of that release>   (run from the repo root)"""
import argparse, collections, html, json, os, re, sys

ap = argparse.ArgumentParser()
ap.add_argument("fr")
ap.add_argument("--rei3", required=True)
a = ap.parse_args()
www = os.path.join(a.rei3, "www")

# 1. Captions: flatten every language file (same keys in all languages).
def flatten(d, p=""):
    for k, v in d.items():
        if isinstance(v, dict):
            yield from flatten(v, p + k + ".")
        elif isinstance(v, list):  # a few captions are lists of lines
            yield p + k, " ".join(map(str, v))
        else:
            yield p + k, str(v)

def plain(t):
    t = re.sub(r"<br\s*/?>|</p>|</li>", " ", t)
    return " ".join(html.unescape(re.sub(r"<[^>]+>", "", t)).split())

langs = sorted(os.listdir(os.path.join(www, "langs")))
texts = collections.defaultdict(dict)  # key -> lang -> text
for lang in langs:
    for k, v in flatten(json.load(open(os.path.join(www, "langs", lang), encoding="utf-8"))):
        texts[k][lang] = plain(v)
nodes = set()  # every key prefix, to resolve dynamic access to sub trees
for k in texts:
    parts = k.split(".")
    nodes.update(".".join(parts[:i]) for i in range(1, len(parts)))

# 2. Components (several per file are possible): caption bindings, used keys, child components.
reBind = re.compile(r"(\w+)\s*:\s*\(?\s*s\s*\)?\s*=>\s*s\.\$store\.getters\.captions((?:\.\w+)*)")
reName = re.compile(r"\bname\s*:\s*'(my-[\w-]+)'")
reTag = re.compile(r"<(my-[\w-]+)")
comps, varTag, keyComps = {}, {}, collections.defaultdict(set)  # comps: tag -> info
fileDefault = {}  # file -> tag of its default export
for root, _, files in os.walk(os.path.join(www, "comps")):
    for f in files:
        if not f.endswith(".js"):
            continue
        rel = os.path.relpath(os.path.join(root, f), os.path.join(www, "comps"))
        src = open(os.path.join(root, f), encoding="utf-8").read()
        default = re.search(r"export\s*\{\s*(\w+)\s+as\s+default", src)
        # One component per "name: 'my-…'"; its body runs to the next component name.
        names = list(reName.finditer(src))
        for i, m in enumerate(names):
            body = src[m.start():names[i + 1].start() if i + 1 < len(names) else len(src)]
            tag = m.group(1)
            head = src[:m.start()]
            decl = list(re.finditer(r"(?:let|const)\s+(My\w+)\s*=\s*\{|export\s+default\s*\{", head))
            if decl:
                var = decl[-1].group(1)
                if (var is None) or (default and default.group(1) == var):
                    fileDefault[rel] = tag
            comps[tag] = {"file": rel, "children": set(reTag.findall(body)) - {tag}}
            binds = {alias: prefix.lstrip(".") for alias, prefix in reBind.findall(body)}
            uses = [(prefix, path, dyn) for alias, prefix in binds.items()
                    for path, dyn in re.findall(r"\b" + alias + r"((?:\.\w+)+)(\[)?", body)]
            uses += [("", p, "") for p in re.findall(r"\$store\.getters\.captions\.([\w.]+)", body)]
            for prefix, path, dyn in uses:
                key = ".".join(x for x in (prefix, path.lstrip(".")) if x)
                while key and key not in texts and key not in nodes:  # cut method calls etc.
                    key = key.rsplit(".", 1)[0] if "." in key else ""
                if key in texts:
                    keyComps[key].add(tag)
                elif key in nodes and dyn:  # dynamic access (x.y[...]): all leaves below
                    for k in texts:
                        if k.startswith(key + "."):
                            keyComps[k].add(tag)

# 3. Routes from scripts.js (children are one level deep).
script = open(os.path.join(www, "scripts.js"), encoding="utf-8").read()
imports = dict(re.findall(r"import (\w+) from './comps/([\w/.]+)'", script))
routes = collections.defaultdict(list)  # component tag -> paths
base = ""
for m in re.finditer(r"path:\s*'([^']*)'|component:\s*(\w+)|meta:\s*\{([^}]*)\}", script):
    if m.group(1) is not None:
        p = m.group(1)
        base = p if p.startswith("/") else base
        cur = {"path": p if p.startswith("/") else base + "/" + p, "nav": ""}
    elif m.group(2):
        tag = fileDefault.get(imports.get(m.group(2), ""))
        if tag:
            routes[tag].append(cur)
    elif m.group(3) and "nav" in m.group(3):
        n = re.search(r"nav:\s*'([^']+)'", m.group(3))
        cur["nav"] = n.group(1) if n else ""

# 4. Navigation entries: router-link target -> caption key of its label.
def static(path):
    return [s for s in re.sub(r"'\s*\+.*", "", path).strip("'/").split("/") if s and not s.startswith(":")]

menus = {}  # first static segment ("admin", "builder") -> [(segments, caption key)]
for f, root in (("admin/admin.js", "admin"), ("builder/builder.js", "builder")):
    src = open(os.path.join(www, "comps", f), encoding="utf-8").read()
    binds = {alias: prefix.lstrip(".") for alias, prefix in reBind.findall(src)}
    for to, alias, path in re.findall(r":?to=\"([^\"]+)\"[^>]*>(?:(?!</router-link>).)*?\{\{\s*(\w+)\.([\w.]+)\s*\}\}", src, re.S):
        if alias in binds:
            menus.setdefault(root, []).append((static(to), binds[alias] + "." + path))
roots = {"admin": "admin.title", "builder": "builder.pageTitle"}

def menuPath(r):
    seg = static(r["path"])
    if not seg or seg[0] not in roots:
        return []
    chain = [roots[seg[0]]]
    for target, key in menus.get(seg[0], []):
        if target == seg or (r["nav"] and target[-1] == r["nav"]) or (len(seg) > 1 and target[1:2] == seg[1:2] and len(target) == 2):
            return chain + [key]
    return chain

# A menu label belongs to the pages it opens, not to the navigation shell showing it.
for tag, rs in routes.items():
    for r in rs:
        chain = menuPath(r)
        if len(chain) > 1:
            keyComps[chain[-1]].add(tag)
navKeys = {k for entries in menus.values() for _, k in entries}
for k in navKeys:
    if len(keyComps[k]) > 1:
        keyComps[k] -= {"my-admin", "my-builder"}

# 5. Places per component: own routes, else routes of the nearest ancestors that have one.
parents = collections.defaultdict(set)
for tag, c in comps.items():
    for t in c["children"]:
        if t in comps:
            parents[t].add(tag)

def places(f):
    seen, todo, depth = {f}, [f], 0
    while todo and depth < 6:
        found = [r for x in todo for r in routes.get(x, [])]
        if found:
            return found, []
        todo = [p for x in todo for p in parents[x] if p not in seen]
        seen.update(todo); depth += 1
    tops = sorted(x for x in seen if not parents[x])
    return [], tops

compOut = {}
for f in sorted({f for fs in keyComps.values() for f in fs}):
    rs, tops = places(f)
    uniq = {r["path"]: r for r in rs}
    compOut[f] = {"file": comps[f]["file"], "routes": [{"path": p, "menu": menuPath(r)} for p, r in sorted(uniq.items())][:8]}
    if tops:
        compOut[f]["within"] = tops[:5]

# How users reach the roots and the components without a route (German, for the model).
# Sources: comps/header.js 27-38 (builder/admin links, only for admins, not on mobile), 224-231 (settings),
# comps/app.js 96 (settings dialog), comps/builder/builder.js 60-170 (module navigation).
ENTRIES = {
    "admin": "Kopfzeile, Server-Symbol rechts (nur Admins, nicht auf Mobilgeräten; im Wartungsmodus mit „Wartung“ beschriftet), dann linkes Menü",
    "builder": "Kopfzeile, Builder-Symbol (nur Admins und nur bei aktivem Builder-Modus), Anwendung wählen, dann linkes Menü der Anwendung",
    "my-settings": "Persönliche Einstellungen: Kopfzeile, Personen-Symbol mit dem Benutzernamen",
    "my-header": "Kopfzeile",
    "my-global-search": "Globale Suche in der Kopfzeile",
    "my-go-form": "in Formularen der Anwendungen",
    "my-pw-reset": "Passwort-Zurücksetzen auf der Anmeldeseite",
    "my-feedback": "Feedback-Dialog",
}

out = {
    "format": "reimdall-ui-index/0",
    "featureRelease": a.fr,
    "source": "REI3 www/langs, www/comps, www/scripts.js (MIT, Copyright (c) 2019-2026 Gabriel Victor Herbert)",
    "languages": langs,
    "entries": ENTRIES,
    "keys": {k: {"t": texts[k], **({"c": sorted(keyComps[k])} if keyComps[k] else {})} for k in sorted(texts)},
    "components": compOut,
}
os.makedirs("packages/ui", exist_ok=True)
path = f"packages/ui/rei3-{a.fr}.json"
with open(path, "w", encoding="utf-8") as fh:
    json.dump(out, fh, ensure_ascii=False, separators=(",", ":"))
used = sum(1 for k in texts if keyComps[k])
routed = sum(1 for c in compOut.values() if c["routes"])
print(f"{path}: {len(texts)} keys x {len(langs)} languages, {used} used in {len(compOut)} components "
      f"({routed} with route), {os.path.getsize(path)//1024} KB")
