"""Stage GTK 3 and WebKitGTK for Debian/Ubuntu desktop builds. Build time only."""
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


# RPATH is relative to each executable, including the WebKit subprocesses.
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
    base = Path(output("pkg-config", "--variable=libdir", "webkit2gtk-4.1").strip())
    wk = base / "webkit2gtk-4.1"
    helpers = list(wk.glob("WebKit*Process"))
    for name in ("WebKitWebProcess", "WebKitNetworkProcess"):
        if wk / name not in helpers:
            raise RuntimeError(f"Missing {wk / name}")
    for p in helpers:
        include(p, lib / "wk" / p.name)
        rpath(lib / "wk" / p.name, "$ORIGIN/..")
    proxy = Path(shutil.which("xdg-dbus-proxy") or "/usr/bin/xdg-dbus-proxy")
    include(proxy, lib / "xdg")
    rpath(lib / "xdg", "$ORIGIN")
    injected = wk / "injected-bundle/libwebkit2gtkinjectedbundle.so"
    include(injected, lib / "wk/injected-bundle" / injected.name)

    # The GL dispatchers and libfido2 are opened with dlopen, so ldd alone
    # misses them. The kernel, glibc and display drivers come from the OS.
    libraries = {}
    for name in ("libGLESv2.so.2", "libEGL.so.1", "libGL.so.1", "libGLX.so.0",
                 "libGLdispatch.so.0", "libfido2.so.1"):
        candidates = [base / name, host / base.relative_to(sdk) / name]
        libraries[name] = next(p for p in candidates if p.is_file())
    for binary in [exe, *helpers, injected, proxy, *libraries.values()]:
        for name, path in dependencies(binary):
            if re.fullmatch(r"lib(c|m|pthread|rt|dl|resolv|util|anl|mvec)\.so\.\d+", name):
                continue
            if libraries.setdefault(name, path).resolve() != path.resolve():
                raise RuntimeError(f"Inconsistent resolution of {name}")
    for name, src in libraries.items():
        include(src, lib / name)
    rpath(exe, "$ORIGIN/lib")

    # Distribution builds ignore WEBKIT_EXEC_PATH. Rebase only these exact
    # NUL-terminated path constants in our private copy. The app selects its
    # own directory before starting GTK. Do not disable the WebKit sandbox.
    engine = lib / "libwebkit2gtk-4.1.so.0"
    data = engine.read_bytes()
    old = "/" + str(wk.relative_to(sdk))
    injection = "/injected-bundle"
    if os.fsencode(old + injection) + b"/\0" in data:
        injection += "/"
    for source, target in [(old, "wk"), (old + injection, "wk" + injection),
                           ("/usr/bin/xdg-dbus-proxy", "xdg")]:
        a = os.fsencode(source) + b"\0"
        b = os.fsencode("/proc/self/cwd/lib/" + target) + b"\0"
        if len(b) > len(a) or a not in data:
            raise RuntimeError(f"Review WebKit paths for this build: {source}")
        data = data.replace(a, b.ljust(len(a), b"\0"))
    engine.write_bytes(data)

    schemas = lib / "schemas"
    for pattern in ("org.gtk.Settings.*.xml", "org.gnome.desktop.*.xml", "org.gnome.system.*.xml"):
        for src in Path("/usr/share/glib-2.0/schemas").glob(pattern):
            include(src, schemas / src.name)
    subprocess.run(["glib-compile-schemas", "--strict", schemas], check=True)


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
