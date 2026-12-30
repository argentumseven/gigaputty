"""Shows the first failures in a log of `go test` as GitHub annotations."""

import pathlib
import re
import sys

log = pathlib.Path(sys.argv[1])
if log.is_file():
    lines = log.read_text(errors="replace").splitlines()
    failures = [i for i, s in enumerate(lines) if re.match(r"^\s*(--- FAIL:|panic:|fatal error:|WARNING: DATA RACE|FAIL\s)", s)]
    for i in failures[:10]:
        detail = " ".join(lines[i:i+2])[:800].replace("%", "%25")
        print(f"::error title=Linux test failure::{detail}")
