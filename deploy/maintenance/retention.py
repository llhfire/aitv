"""Prune completed BeefTV releases and the Go compiler cache on the systemd host."""
import argparse
import fcntl
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

MOUNTS = Path("/proc/self/mountinfo")
KEEP = 5
CACHE_LIMIT = 2 * 1024**3
NAME = re.compile(r"(?:[0-9]{8}-[a-z0-9]+(?:-[a-z0-9]+)*|[0-9a-f]{8})")
LAYOUT = {"creative-preview", "dist", "agent-host", "plugin-packages"}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def active_release(releases):
    def prop(key):
        return output("systemctl", "show", "beeftv.service", "--value", "-p", key)

    require(prop("ActiveState") == "active", "service inactive")
    path = Path(prop("WorkingDirectory"))
    pid = int(prop("MainPID"))
    require(pid > 1 and path.parent == releases and path.resolve(strict=True) == path
            and os.readlink(f"/proc/{pid}/exe") == str(path / "creative-preview"),
            "running executable does not match configured release")
    return path


def protected_paths(releases, active):
    protected = {active}
    # Older deployments have no per-release unit snapshot.
    unit = releases.parent / "private/backups" / active.name / "beeftv.service"
    if unit.is_file():
        previous = [Path(line.split("=", 1)[1]) for line in unit.read_text().splitlines()
                    if line.startswith("WorkingDirectory=")]
        require(len(previous) == 1 and previous[0].parent == releases, "unknown rollback target")
        protected.add(previous[0])
    for proc in Path("/proc").glob("[0-9]*"):
        try:
            if (proc / "comm").read_text().strip() in {"go", "compile", "link"}:
                return None
            for attr in ("cwd", "exe"):
                target = Path(os.readlink(proc / attr))
                if releases in target.parents:
                    protected.add(releases / target.relative_to(releases).parts[0])
        except (FileNotFoundError, ProcessLookupError):
            continue
    return protected


def complete(path):
    if not NAME.fullmatch(path.name) or path.is_symlink() or not path.is_dir():
        return False
    if {child.name for child in path.iterdir()} != LAYOUT:
        return False
    if any((path / entry).is_symlink() for entry in LAYOUT):
        return False
    return (all((path / name).is_file() and (path / name).stat().st_size > 0
                for name in ("creative-preview", "dist/index.html", "agent-host/server.mjs"))
            and os.access(path / "creative-preview", os.X_OK)
            and (path / "plugin-packages").is_dir())


def plan(releases, protected):
    require(releases.resolve(strict=True) == releases, "unsafe release root")
    candidates = []
    for path in releases.iterdir():
        if complete(path):
            candidates.append(path)
        else:
            print("skip unrecognized or incomplete:", repr(path.name))
    require(protected.issubset(candidates), "missing active, running or rollback release")
    candidates.sort(key=lambda p: ((p / "creative-preview").stat().st_mtime_ns,
                                   p.stat().st_mtime_ns, p.name), reverse=True)
    kept = set(candidates[:KEEP]) | protected
    return [p for p in candidates if p in kept], [p for p in candidates if p not in kept]


def clean_cache(root, apply):
    cache = root / "build/gocache"
    require(cache.resolve(strict=True) == cache and (cache / "README").is_file(),
            "unexpected Go cache location")
    size = int(output("du", "-sx", "-B1", cache).split()[0])
    print("compiler cache bytes:", size)
    if size > CACHE_LIMIT:
        print("clear compiler cache" if apply else "would clear compiler cache")
        if apply:
            subprocess.run([root / "toolchain/go/bin/go", "clean", "-cache"], check=True,
                           cwd=root / "build", env={"PATH": "/usr/bin:/bin", "GOCACHE": str(cache),
                           "GOMODCACHE": str(root / "build/gomodcache"), "GOPROXY": "off",
                           "GOTOOLCHAIN": "local", "GOENV": "off"})


def run(root, apply):
    releases = root / "releases"
    active = active_release(releases)
    protected = protected_paths(releases, active)
    if protected is None:
        print("build in progress, skipping maintenance")
        return
    kept, old = plan(releases, protected)
    print("keep:", *(p.name for p in kept))
    print("expired:", len(old), *(p.name for p in old))
    if old and apply:
        require(shutil.rmtree.avoids_symlink_attacks, "unsafe directory removal platform")
        # Never cross nested mounts, including bind mounts on the same device.
        for line in MOUNTS.read_text().splitlines():
            path = Path(line.split()[4])
            require(releases not in path.parents, "mount inside releases")
        require(active_release(releases) == active and protected_paths(releases, active) == protected,
                "deployment changed during preflight")
        for path in reversed(old):
            require(path.parent == releases and complete(path), "release changed during cleanup")
            shutil.rmtree(path)
            print("removed:", path.name, flush=True)
    clean_cache(root, apply)
    print("free bytes:", shutil.disk_usage(root).free)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="delete expired releases and oversized cache")
    args = parser.parse_args()
    root = Path("/opt/beeftv")
    with (root / "private/publish.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            print("deployment busy, skipping maintenance")
            return
        run(root, args.apply)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.CalledProcessError) as error:
        sys.exit(f"Maintenance stopped: {error}")
