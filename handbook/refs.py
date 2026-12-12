#!/usr/bin/env python3
"""Checks references into the REI3 source (decision V17): every cited file must exist in the REI3
release and every cited line must lie within it. Used by handbook/build.py for the handbook source and
for the comments in this repository's Go code and builders; standalone it checks only the latter.
Usage: python3 handbook/refs.py --rei3 <REI3 source dir>   (run from the repo root)"""
import os, re, sys

# A reference is a file path with an optional line list: form.js 1784, 1857-1858
reRef = re.compile(r"((?:[\w-]+/)*[\w-]+\.(?:go|js|html))\b"
                   r"(?:\s*:?\s*(\d+(?:\s*[-–]\s*\d+)?(?:\s*,\s*\d+(?:\s*[-–]\s*\d+)?)*))?")


def files(root, exts):
    """Maps base name -> paths of all files with one of exts below root."""
    idx = {}
    for d, dirs, names in os.walk(root):
        dirs[:] = [x for x in dirs if x not in (".git", "node_modules", "__pycache__")]
        for f in names:
            if f.endswith(exts):
                idx.setdefault(f, []).append(os.path.join(d, f).replace(os.sep, "/"))
    return idx


def find(text):
    """Returns (path, last cited line or 0) for each reference in text."""
    return [(p, max(map(int, re.findall(r"\d+", nums))) if nums else 0) for p, nums in reRef.findall(text)]


def check(rei3, refs, own=None):
    """refs: (where, path, last line). References to files of this repository (own index) that REI3 lacks
    are skipped. Returns error lines."""
    idx, errors, lines = files(rei3, (".go", ".js", ".html")), [], {}
    for where, path, last in refs:
        cands = [p for p in idx.get(os.path.basename(path), []) if p.endswith("/" + path)]
        if not cands:
            if own and any(p.endswith("/" + path) for p in own.get(os.path.basename(path), [])):
                continue
            errors.append(f"{where}: {path} not found in {rei3}")
            continue
        if last:
            n = max(lines.setdefault(p, sum(1 for _ in open(p, encoding="utf-8", errors="replace"))) for p in cands)
            if last > n:
                errors.append(f"{where}: {path} {last} is beyond the end ({n} lines)")
    return errors


def code_refs(root="."):
    """References in comments of the Go code and the Python builders of this repository."""
    refs = []
    paths = sorted(p for ps in files(root, (".go", ".py")).values() for p in ps)
    for path in [p for p in paths if not re.search(r"handbook/rei3-[\d.]+\.py$", p)]:  # checked per topic by build.py
        mark = "//" if path.endswith(".go") else "#"
        for no, line in enumerate(open(path, encoding="utf-8"), 1):
            i = line.find(mark)
            if i >= 0:
                refs += [(f"{path.removeprefix('./')}:{no}", p, last) for p, last in find(line[i + len(mark):])]
    return refs


def check_code(rei3, root="."):
    refs = code_refs(root)
    return refs, check(rei3, refs, files(root, (".go", ".js", ".html")))


if __name__ == "__main__":
    import argparse
    ap = argparse.ArgumentParser()
    ap.add_argument("--rei3", required=True, help="REI3 source tree")
    a = ap.parse_args()
    refs, errors = check_code(a.rei3)
    if errors:
        sys.exit("source references in code (re-check these places):\n  " + "\n  ".join(errors))
    print(f"{len(refs)} source references in code checked")
