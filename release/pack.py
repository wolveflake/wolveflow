#!/usr/bin/env python3
"""Writes a reproducible .tar.gz of a directory: sorted entries, fixed
timestamps and root ownership, so the same inputs give the same bytes.

Usage: pack.py <dir> <out.tar.gz>   (the archive's top folder is <dir>'s name)
"""
import gzip
import os
import sys
import tarfile

src, out = sys.argv[1], sys.argv[2]
top = os.path.basename(os.path.normpath(src))
EPOCH = 946684800  # 2000-01-01, fixed so rebuilds are byte-identical


def entries(root):
    yield root
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames.sort()
        for name in sorted(dirnames) + sorted(filenames):
            yield os.path.join(dirpath, name)


with open(out, "wb") as raw, gzip.GzipFile(fileobj=raw, mode="wb", mtime=EPOCH, filename="") as gz, \
        tarfile.open(fileobj=gz, mode="w", format=tarfile.PAX_FORMAT) as tar:
    for path in entries(src):
        rel = os.path.relpath(path, src)
        info = tar.gettarinfo(path, arcname=top if rel == "." else os.path.join(top, rel))
        info.mtime, info.uid, info.gid, info.uname, info.gname = EPOCH, 0, 0, "", ""
        info.mode = 0o755 if info.isdir() or info.mode & 0o111 else 0o644
        if info.isfile():
            with open(path, "rb") as f:
                tar.addfile(info, f)
        else:
            tar.addfile(info)
