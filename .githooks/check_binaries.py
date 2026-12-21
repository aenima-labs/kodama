#!/usr/bin/env python3
"""Reject compiled binaries, archives and oversized files. No dependencies.

    check_binaries.py --staged          what is about to be committed (pre-commit)
    check_binaries.py --range A..B      every file added or changed by any commit
                                        in the range, even if a later one deletes it
    check_binaries.py --tree [REV]      every file in a revision (default HEAD)

Git keeps a file forever once it is committed, so there is no per-commit
override. A new kind of media goes in MEDIA, a justified large file in LARGE,
and both are reviewed in the pull request.
"""

import re
import subprocess
import sys

MAX_BYTES = 1_000_000

# Binary files that belong in the repository: images, fonts, documents.
MEDIA = re.compile(r"\.(png|jpe?g|gif|webp|ico|icns|ttf|otf|woff2?|pdf)$", re.I)

# Files allowed above MAX_BYTES. Exact paths only.
LARGE = {
    "assets/brand/tree/reference/illustration.png",
    "demo/slush/handout.pdf",
}

# Never allowed, whatever the name or size.
MAGIC = {
    b"\x7fELF": "Linux executable or library",
    b"\xcf\xfa\xed\xfe": "macOS executable or library",
    b"\xce\xfa\xed\xfe": "macOS executable or library",
    b"\xca\xfe\xba\xbe": "macOS universal binary or Java class",
    b"\xca\xfe\xba\xbf": "macOS universal binary",
    b"MZ": "Windows executable or library",
    b"\0asm": "WebAssembly module",
    b"!<arch>\n": "static library",
    b"PK\x03\x04": "zip archive (also jar, apk, ipa, docx)",
    b"\x1f\x8b": "gzip archive",
    b"BZh": "bzip2 archive",
    b"\xfd7zXZ\0": "xz archive",
    b"\x28\xb5\x2f\xfd": "zstd archive",
    b"7z\xbc\xaf\x27\x1c": "7z archive",
    b"SQLite format 3\0": "SQLite database",
    b"GGUF": "model weights",
}


def git(*args, stdin=None):
    return subprocess.run(
        ["git", *args], input=stdin, stdout=subprocess.PIPE, check=True
    ).stdout


def changed(raw):
    """(sha, path) pairs from `git diff --raw -z --no-renames` style output."""
    fields = raw.split(b"\0")
    i = 0
    while i < len(fields) - 1:
        meta = fields[i].strip()
        if not meta.startswith(b":"):
            i += 1
            continue
        _, mode, _, sha, status = meta.split()
        if status != b"D" and mode in (b"100644", b"100755"):
            yield sha.decode(), fields[i + 1].decode(errors="replace")
        i += 2


def files(argv):
    raw = ["--raw", "-z", "--no-abbrev", "--no-renames"]
    if argv == ["--staged"]:
        return set(changed(git("diff", "--cached", *raw)))
    if len(argv) == 2 and argv[0] == "--range":
        # -m: also compare merge commits with each parent, so a file added
        # while resolving a merge is seen.
        return set(changed(git("log", "-m", "--root", "--format=", *raw, argv[1])))
    if argv[:1] == ["--tree"] and len(argv) <= 2:
        out = set()
        for entry in git("ls-tree", "-r", "-z", (argv + ["HEAD"])[1]).split(b"\0"):
            if entry:
                meta, path = entry.split(b"\t", 1)
                _, kind, sha = meta.split()
                if kind == b"blob":
                    out.add((sha.decode(), path.decode(errors="replace")))
        return out
    sys.exit(__doc__)


def problem(path, data):
    for magic, what in MAGIC.items():
        # "MZ" and "BZh" are also plausible text, so they need a NUL byte too.
        if data.startswith(magic) and (len(magic) > 3 or b"\0" in data[:8000]):
            return what
    if b"\0" in data[:8000] and not MEDIA.search(path):
        return "binary file of a kind that is not allowed"
    if len(data) > MAX_BYTES and path not in LARGE:
        return f"{len(data) / 1e6:.1f} MB, over the {MAX_BYTES / 1e6:.0f} MB limit"
    return None


def main(argv):
    found = []
    wanted = sorted(files(argv), key=lambda f: f[1])
    if wanted:
        out = git("cat-file", "--batch", stdin="".join(f"{s}\n" for s, _ in wanted).encode())
        pos = 0
        for _, path in wanted:
            end = out.index(b"\n", pos)
            size = int(out[pos:end].split()[2])
            why = problem(path, out[end + 1 : end + 1 + size])
            if why:
                found.append(f"  {path}: {why}")
            pos = end + size + 2
    if found:
        print("Binaries and large files must not be committed:", *found, sep="\n", file=sys.stderr)
        print(
            "Remove them from the commit (and from the branch's history if already "
            "committed),\nand add build output to .gitignore. The rule: CLAUDE.md, "
            '"No binaries in git".',
            file=sys.stderr,
        )
        return 1
    print(f"no binaries: {len(wanted)} files checked")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
