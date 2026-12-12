#!/usr/bin/env python3
"""Writes the REI3 handbook into a version package (handbook/rei3-<fr>.py holds the content) and
checks that every chapter of the official REI3 documentation is mapped to a topic (DOCS).
Usage: python3 handbook/build.py 3.13 --rei3 <REI3 source dir of that release>   (run from the repo root)"""
import argparse, html.parser, importlib.util, json, os, re, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import refs as refs_mod  # noqa: E402

ap = argparse.ArgumentParser()
ap.add_argument("fr")
ap.add_argument("--rei3", required=True, help="REI3 source tree (www/help/*.html)")
a = ap.parse_args()

spec = importlib.util.spec_from_file_location("hb", f"handbook/rei3-{a.fr}.py")
hb = importlib.util.module_from_spec(spec); spec.loader.exec_module(hb)


class Headings(html.parser.HTMLParser):
    """Collects (id, text) of h1/h2 in document order."""
    def __init__(self):
        super().__init__(); self.out, self.cur = [], None
    def handle_starttag(self, tag, attrs):
        if tag in ("h1", "h2"):
            self.cur = [dict(attrs).get("id", ""), ""]
    def handle_data(self, d):
        if self.cur is not None:
            self.cur[1] += d
    def handle_endtag(self, tag):
        if tag in ("h1", "h2") and self.cur is not None:
            self.out.append((self.cur[0], " ".join(self.cur[1].split()))); self.cur = None


def headings(name):
    p = Headings(); p.feed(open(f"{a.rei3}/www/help/{name}.html", encoding="utf-8").read())
    return p.out


errors = []
docs = {name: [] for name in hb.TOPICS}
for doc, label in (("admin", "Admin-Doku"), ("builder", "Builder-Doku")):
    en = headings(f"en_us_{doc}")
    # German titles where a German document exists with the same structure (admin only in 3.13).
    try:
        de = headings(f"de_de_{doc}")
        de = de if len(de) == len(en) else None
    except FileNotFoundError:
        de = None
    mapping = hb.DOCS[doc]
    for i, (cid, title) in enumerate(en):
        topic = mapping.get(cid)
        if topic is None:
            errors.append(f"{doc}#{cid} ({title}) is not mapped")
        elif not topic.startswith("-"):
            if topic not in hb.TOPICS:
                errors.append(f"{doc}#{cid}: unknown topic {topic}")
            else:
                t = f"{de[i][1]} / {title}" if de and de[i][1] != title else title
                docs[topic].append(f"{label}: {t}")
    for cid in set(mapping) - {c for c, _ in en}:
        errors.append(f"{doc}#{cid} is mapped but not in the documentation")
if errors:
    sys.exit("documentation coverage:\n  " + "\n  ".join(errors))


# Source references (V17): every file cited in the handbook source (comments or topic texts) and in the
# comments of this repository's code must exist in this REI3 release, and a cited line must not lie beyond
# the end of the file. A failure names the topic or code place to re-check (handbook/refs.py).
reTopic = re.compile(r'^    "(\w+)": \{"title"')
refs, topic, pending = [], "(global)", []
for no, line in enumerate(open(f"handbook/rei3-{a.fr}.py", encoding="utf-8"), 1):
    m = reTopic.match(line)
    if m:
        topic = m.group(1)
        refs += [(f"{topic} (line {n})", p, l) for n, p, l in pending]; pending = []
    found = [(no, *r) for r in refs_mod.find(line)]
    if line.lstrip().startswith("#"):
        pending += found  # comments precede the topic they document
    else:
        refs += [(f"{topic} (line {n})", p, l) for n, p, l in found]
refs += [(f"(global) (line {n})", p, l) for n, p, l in pending]
errors += refs_mod.check(a.rei3, refs)
coderefs, codeErrors = refs_mod.check_code(a.rei3)
errors += codeErrors
refs += coderefs
if errors:
    sys.exit("source references (re-check these topics and code places):\n  " + "\n  ".join(errors))

# Search terms (ALIASES): known topic, valid form, each term once and never a topic name.
seen = {}
for name, terms in hb.ALIASES.items():
    if name not in hb.TOPICS:
        errors.append(f"ALIASES: unknown topic {name}")
    for t in terms:
        if not re.fullmatch(r"[a-z0-9_]+", t):
            errors.append(f"ALIASES: {t!r} ({name}) not lower case a-z, 0-9, _")
        if t in hb.TOPICS:
            errors.append(f"ALIASES: {t!r} ({name}) is a topic name")
        if t in seen:
            errors.append(f"ALIASES: {t!r} in {seen[t]} and {name}")
        seen[t] = name
if errors:
    sys.exit("search terms:\n  " + "\n  ".join(errors))

topics = {}
for name, t in hb.TOPICS.items():
    extra = {}
    if docs[name]:
        extra["docs"] = docs[name]
    if hb.ALIASES.get(name):
        extra["aliases"] = hb.ALIASES[name]
    topics[name] = dict(t, **extra)

path = f"packages/rei3-{a.fr}.json"
pkg = json.load(open(path, encoding="utf-8"))
pkg["handbook"] = {"core": hb.CORE, "topics": topics, "hints": hb.HINTS, "patterns": hb.PATTERNS}

# Installation defaults of the readable settings: initial values first, keys added by later upgrades from there.
defaults, reValue = {}, re.compile(r"\('(\w+)',\s*(?:'([^']*)'|(\d+))\)")
for src in ("db_initialize/db_initialize.go", "db_upgrade/db_upgrade.go"):
    text = open(f"{a.rei3}/db/{src}", encoding="utf-8").read()
    for block in re.findall(r"INSERT INTO instance\.config \(name, ?value\)\s+VALUES(.*?);\n", text, re.S):
        for k, quoted, num in reValue.findall(block):
            defaults.setdefault(k, quoted or num)
pkg["configDefaults"] = {k: defaults[k] for ks in pkg["configKeys"].values() for k in ks
                         if k in defaults and k != "updateCheckVersion"}  # a result, not a setting
with open(path, "w", encoding="utf-8") as f:
    json.dump(pkg, f, indent="\t", ensure_ascii=False)
    f.write("\n")
mapped = sum(len(v) for v in docs.values())
print(f"{path}: {len(hb.CORE)} core, {len(hb.TOPICS)} topics, {len(hb.HINTS)} hints, {len(hb.PATTERNS)} patterns, "
      f"{mapped} doc chapters mapped, {len(seen)} search terms, {len(refs)} source references checked")
