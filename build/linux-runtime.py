"""Stage native window, input, and security key libraries for Debian/Ubuntu desktop builds. Build time only."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

root = Path(sys.argv[1]).resolve()
exe = root / "gigaputty"
lib = root / "lib"
sdk = Path(os.environ.get("PKG_CONFIG_SYSROOT_DIR") or "/").resolve()
host = Path("/")
origins = set()


def output(*cmd):
    return subprocess.check_output(cmd, text=True, env={**os.environ, "LC_ALL": "C"})


def include(src, dst):
    src = Path(src).resolve(strict=True)
    origins.add(src)
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(src, dst)
    dst.chmod(0o755 if src.stat().st_mode & 0o111 else 0o644)


# The executable looks up its libraries next to itself, including dlopen.
# No launcher, FUSE mount, system library installation or LD_LIBRARY_PATH
# exported to the user's shell is needed.
def rpath(binary, path):
    subprocess.run(["patchelf", "--force-rpath", "--set-rpath", path, binary], check=True)


def dependencies(binary):
    for line in output("ldd", binary).splitlines():
        if "=> not found" in line:
            raise RuntimeError(line)
        dep = re.match(r"\s*(\S+) => (/.+) \(0x", line)
        if dep:
            yield dep[1], Path(dep[2])


def stage():
    arch = output("dpkg-architecture", "-qDEB_HOST_MULTIARCH").strip()
    base = sdk / "usr/lib" / arch
    # The GL dispatchers and libfido2 are opened with dlopen, so ldd alone
    # misses them. The kernel, glibc and display drivers come from the OS.
    libraries = {}
    for name in ("libGLESv2.so.2", "libEGL.so.1", "libGL.so.1", "libGLX.so.0",
                 "libGLdispatch.so.0", "libfido2.so.1"):
        candidates = [base / name, host / base.relative_to(sdk) / name]
        libraries[name] = next(p for p in candidates if p.is_file())
    for binary in [exe, *libraries.values()]:
        for name, path in dependencies(binary):
            if re.fullmatch(r"lib(c|m|pthread|rt|dl|resolv|util|anl|mvec)\.so\.\d+", name):
                continue
            if libraries.setdefault(name, path).resolve() != path.resolve():
                raise RuntimeError(f"Inconsistent resolution of {name}")
    for name, src in libraries.items():
        include(src, lib / name)
    rpath(exe, "$ORIGIN/lib")


def notices():
    # Keep the package notices, plus common license texts they reference.
    dest = lib / "notices"
    packages = {}
    pending = origins.copy()
    for prefix in dict.fromkeys([sdk, host]):
        paths = {str(p.relative_to(prefix)) for p in pending if p.is_relative_to(prefix)}
        if not paths:
            continue
        database = prefix / "var/lib/dpkg"
        versions = dict(row.split("\t") for row in output(
            "dpkg-query", "--admindir=" + str(database), "-W",
            "-f=${binary:Package}\\t${Version}\\n").splitlines())
        for index in (database / "info").glob("*.list"):
            files = set(index.read_text(errors="surrogateescape").splitlines())
            matched = {p for p in paths if "/" + p in files or
                       (p.startswith("usr/lib/") and p[3:] in files)}
            if not matched:
                continue
            name = index.stem.split(":")[0]
            version = versions[index.stem]
            if packages.setdefault(name, version) != version:
                raise RuntimeError(f"Multiple versions of {name}")
            target = dest / name
            target.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(prefix / "usr/share/doc" / name / "copyright", target / "LICENSE")
            paths -= matched
            pending.difference_update(prefix / p for p in matched)
    if pending:
        raise RuntimeError("Missing package metadata for " + str(pending))
    shutil.copytree("/usr/share/common-licenses", dest / "common-licenses")
    (dest / "packages.json").write_text(json.dumps(
        [dict(name=n, version=v) for n, v in sorted(packages.items())], indent=2) + "\n")


stage()
notices()
