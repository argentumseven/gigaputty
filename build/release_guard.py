"""Read-only checks for a GigaPuTTY release, using the GitHub CLI."""

import json
import os
import re
import subprocess
import sys
from pathlib import Path

REPO = "argentumseven/gigaputty"
WORKFLOW = ".github/workflows/build.yml"


def api(path):
    data = subprocess.check_output(["gh", "api", "--hostname", "github.com", f"repos/{REPO}/{path}"])
    return json.loads(data)


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def check_main(sha):
    require(re.fullmatch("[0-9a-f]{40}", sha), "Invalid commit ID")
    require(api("commits/refs/heads/main")["sha"] == sha, "Release must point at the tip of main")
    # A tag or PR build on the same SHA cannot stand in for this branch push.
    runs = api(f"actions/workflows/build.yml/runs?branch=main&event=push&head_sha={sha}&per_page=1")["workflow_runs"]
    require(runs, "No main build for this commit")
    run = runs[0]
    require(run["head_repository"]["full_name"] == REPO and run["path"] == WORKFLOW
            and run["head_branch"] == "main" and run["head_sha"] == sha
            and run["event"] == "push" and run["status"] == "completed"
            and run["conclusion"] == "success", "The latest main build must have passed")
    jobs = api(f"actions/runs/{run['id']}/jobs?filter=latest&per_page=100")["jobs"]
    validation = [job for job in jobs if job["name"] == "validation"]
    require(len(validation) == 1 and validation[0]["head_sha"] == sha
            and validation[0]["status"] == "completed" and validation[0]["conclusion"] == "success",
            "The main build must include a successful validation job")
    print(f"Validated {sha} on main in run {run['id']}")


def check_tag(env, sha):
    owner = REPO.split("/")[0]
    require(env["GITHUB_REPOSITORY"] == REPO and env["GITHUB_EVENT_NAME"] == "push"
            and env["GITHUB_ACTOR"] == owner and env["GITHUB_TRIGGERING_ACTOR"] == owner,
            "Only a release initiated by the repository owner can publish")
    tag = env["GITHUB_REF_NAME"]
    require(re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag) and env["GITHUB_REF"] == f"refs/tags/{tag}",
            "Expected a vMAJOR.MINOR.PATCH tag")
    require(sha == env["GITHUB_SHA"] == api(f"commits/refs/tags/{tag}")["sha"],
            "Checked out commit and tag must match the push")
    notes = Path("docs/releases") / f"{tag}.md"
    require(notes.is_file() and not notes.is_symlink() and notes.stat().st_size, "Missing release notes")


if __name__ == "__main__":
    head = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    if sys.argv[1:] != ["--check-main"]:
        require(len(sys.argv) == 1, "Usage: release_guard.py [--check-main]")
        check_tag(os.environ, head)
    check_main(head)
