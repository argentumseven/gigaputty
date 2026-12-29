"""Apply or verify repository controls from a trusted, owner-authenticated gh session."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

REPO = "argentumseven/gigaputty"
OWNER_ID = 170485196
REPO_ID = 1510372518
ACTIONS_ID = 15368  # GitHub Actions, the source of the validation check


def find_gh():
    if sys.platform == "win32":
        # PowerShell can still have the PATH from before the MSI install.
        for key in ("ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"):
            folder = os.environ.get(key)
            if folder:
                exe = Path(folder) / "GitHub CLI" / "gh.exe"
                if exe.is_file():
                    return str(exe)
    cli = shutil.which("gh")
    if cli:
        return cli
    install = ("Run winget install --id GitHub.cli -e in PowerShell, then reopen PowerShell."
               if sys.platform == "win32" else "Install GitHub CLI from https://cli.github.com/")
    raise SystemExit(f"GitHub CLI (gh) was not found. {install}\n"
                     "Then run gh auth login --hostname github.com --web and retry this script.")


def api(path, method="GET", data=None):
    args = [find_gh(), "api", "--hostname", "github.com", "--method", method, path]
    if data is not None:
        args += ["--input", "-"]
    result = subprocess.run(args, encoding="utf-8", input=json.dumps(data) if data is not None else None,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if result.returncode:
        details = result.stderr.strip()
        if result.stdout.strip():
            try:
                payload = json.loads(result.stdout)
                if isinstance(payload, dict) and payload.get("errors"):
                    details += " " + json.dumps(payload["errors"])
            except ValueError:
                pass
        raise RuntimeError(f"{method} {path} failed. {details}")
    return json.loads(result.stdout) if result.stdout.strip() else {}


def repo(path="", *args):
    return api(f"repos/{REPO}{path}", *args)


def policy(name, target, ref, rules, owner=False):
    bypass = [{"actor_type": "User", "actor_id": OWNER_ID, "bypass_mode": "always"}] if owner else []
    return {
        "name": name, "target": target, "enforcement": "active", "bypass_actors": bypass,
        "conditions": {"ref_name": {"include": [ref], "exclude": []}},
        "rules": rules,
    }


# Only the owner can promote builds or create tags. Keep that permission separate
# so even the owner must pass CI and cannot force-push, move tags or delete refs.
MAIN = "refs/heads/main"
TAGS = "refs/tags/v*"
POLICIES = [
    policy("Protect main history and require validation", "branch", MAIN, [
        {"type": "deletion"}, {"type": "non_fast_forward"},
        {"type": "required_status_checks", "parameters": {
            "strict_required_status_checks_policy": True,
            "required_status_checks": [{"context": "validation", "integration_id": ACTIONS_ID}],
        }},
    ]),
    policy("Reserve main updates for the owner", "branch", MAIN, [{"type": "update"}], owner=True),
    policy("Freeze version tags", "tag", TAGS, [{"type": "update"}, {"type": "deletion"}]),
    policy("Reserve version tag creation for the owner", "tag", TAGS, [{"type": "creation"}], owner=True),
]


def matches(actual, expected):
    # GitHub adds IDs, timestamps and default parameters, and may reorder rules.
    if isinstance(expected, dict):
        return isinstance(actual, dict) and all(
            k in actual and matches(actual[k], v) for k, v in expected.items())
    if isinstance(expected, list):
        return isinstance(actual, list) and len(actual) == len(expected) and all(
            any(matches(a, e) for a in actual) for e in expected)
    return actual == expected


def ensure_policy(wanted, existing, apply):
    name = wanted["name"]
    found = [r for r in existing if r["name"] == name]
    if not found and apply:
        found = [repo("/rulesets", "POST", wanted)]
    if len(found) != 1:
        raise RuntimeError(f"Expected one repository ruleset named {name!r}")
    actual = repo(f"/rulesets/{found[0]['id']}")
    if not matches(actual, wanted):
        raise RuntimeError(f"Review the existing ruleset {name!r}. It differs and was left unchanged.")


def feature(path, apply):
    if apply:
        repo(path, "PUT")
    state = repo(path)
    # Vulnerability alerts return 204 when enabled. Disabled services return 404.
    if (path != "/vulnerability-alerts" and not state.get("enabled")) or state.get("paused"):
        raise RuntimeError(f"Not active: {path}")


def scanning(apply):
    desired = {name: {"status": "enabled"} for name in
               ("secret_scanning", "secret_scanning_push_protection")}
    if apply:
        repo("", "PATCH", {"security_and_analysis": desired})
    if not matches(repo().get("security_and_analysis"), desired):
        raise RuntimeError("Could not verify both secret scanning and push protection")


def configure(apply):
    info = repo()
    if (info["id"] != REPO_ID or info["full_name"] != REPO or info["owner"]["id"] != OWNER_ID
            or info["default_branch"] != "main" or not info.get("permissions", {}).get("admin")
            or api("user")["id"] != OWNER_ID):
        raise SystemExit("Use the GigaPuTTY owner's GitHub CLI account for this repository")

    errors = []

    def attempt(name, operation, *args):
        try:
            operation(*args)
        except RuntimeError as error:
            errors.append(name)
            print(f"Unverified - {name}. {error}", file=sys.stderr)
        else:
            print(f"Verified - {name}")

    for name in ("immutable-releases", "vulnerability-alerts", "automated-security-fixes"):
        attempt(name, feature, "/" + name, apply)
    attempt("secret scanning and push protection", scanning, apply)

    checks = repo("/commits/main/check-runs?check_name=validation&per_page=100")["check_runs"]
    if not any(c["name"] == "validation" and c["app"]["id"] == ACTIONS_ID
               and c["conclusion"] == "success" for c in checks):
        raise SystemExit("Wait for validation to pass on main before configuring rulesets")
    existing = repo("/rulesets?includes_parents=false&per_page=100")
    if len(existing) >= 100:
        raise SystemExit("Review the existing repository rulesets before proceeding")
    for wanted in POLICIES:
        attempt(wanted["name"], ensure_policy, wanted, existing, apply)
    if errors:
        raise SystemExit("Some controls remain unverified. Use an owner login with repository "
                         "Administration access and check the errors above.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="Enable controls and create missing rulesets")
    try:
        configure(parser.parse_args().apply)
    except (OSError, RuntimeError) as exc:
        raise SystemExit(str(exc))
