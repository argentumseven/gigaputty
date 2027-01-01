#!/usr/bin/env python3
"""Write internal/maker/makers.gz, the companies behind MAC addresses.

The source is the public listing of the IEEE Registration Authority, which
asserts no copyright in it:

    https://standards-oui.ieee.org/oui/oui.csv
    https://standards-oui.ieee.org/oui28/mam.csv
    https://standards-oui.ieee.org/oui36/oui36.csv

Give these files, or the index.json of the npm package oui-data, which is the
same listing in one file:

    python3 build/makers.py oui.csv mam.csv oui36.csv
"""
import csv
import gzip
import json
import pathlib
import sys

out = pathlib.Path(__file__).resolve().parent.parent / "internal/maker/makers.gz"


def read(name):
    with open(name, encoding="utf-8", newline="") as f:
        if name.endswith(".json"):
            for prefix, text in json.load(f).items():
                yield prefix, text.split("\n")[0]
            return
        for row in csv.reader(f):
            if row[0].startswith("MA-"):
                yield row[1], row[2]


def main():
    by = {}
    for name in sys.argv[1:]:
        for prefix, company in read(name):
            prefix = prefix.replace(":", "").upper()
            company = "".join(c for c in " ".join(company.split()) if c.isprintable())
            if len(prefix) not in (6, 7, 9) or int(prefix, 16) < 0:
                sys.exit(f"{name}: {prefix} is no prefix")
            if company and company.lower() != "private":
                by.setdefault(company, set()).add(prefix)
    if len(by) < 20000:
        sys.exit("this is not the whole listing")
    lines = "".join(f"{c}\t{' '.join(sorted(p))}\n" for c, p in sorted(by.items()))
    out.write_bytes(gzip.compress(lines.encode(), 9, mtime=0))
    print(f"{out}: {sum(map(len, by.values()))} prefixes of {len(by)} companies")


if __name__ == "__main__":
    main()
