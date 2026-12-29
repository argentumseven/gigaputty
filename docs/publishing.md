# Publishing GigaPuTTY

Use the owner's GitHub account. No second reviewer, long-lived release token or
private signing key is required. Use Git, Python 3 and the GitHub CLI (`gh`).
Run the commands from the repository root.

## One-time GitHub settings

Review [the settings script](../build/github_settings.py) in a trusted checkout.
Run it on a computer where `gh` is signed in as the repository owner with
**Administration** access. GitHub App connections can allow pushes but deny
settings changes. Keep admin credentials out of the repository and Actions.

On Windows, if you need GitHub CLI, run these commands in PowerShell. Using
the installation path lets you sign in from the same window after installation.

```powershell
winget install --id GitHub.cli -e
& "$env:ProgramFiles\GitHub CLI\gh.exe" auth login --hostname github.com --web --git-protocol https
```

The settings script checks the standard Windows installation folders even
before your terminal picks up the updated `PATH`. For other `gh` commands,
open a new terminal after installation.

Apply the settings and verify them from the repository root.

```sh
python3 build/github_settings.py --apply
python3 build/github_settings.py
```

On Windows use `py -3` in place of `python3`. The second command checks the
live settings without changing them. A failed check means that the corresponding
protection is unverified. The script leaves unrelated and conflicting rules
alone. Wait for the first successful `validation` check on `main` before setup.

The four rulesets do the following when applied.

- Block force pushes and deletion of `main`. Require the GitHub Actions
  `validation` check before updating it. Pull requests must be up to date.
- Reserve updates of `main` for the owner.
- Prevent changes to or deletion of existing `v*` tags.
- Reserve creation of `v*` tags for the owner.

The owner exception applies only to who can update `main` and create a tag.
The checks and history protections apply to the owner too. The setup also
enables immutable releases, Dependabot alerts and security updates, secret
scanning and push protection. Immutability applies to **future releases**.
It does not change already published assets.

## Dependency security updates

The [Dependabot configuration](../.github/dependabot.yml) sets
`open-pull-requests-limit: 0` for GitHub Actions, Go and npm. This disables
routine version pull requests. GitHub handles security alerts and security
pull requests separately. Review each proposed fix before merging it.

GigaPuTTY maintains [its own SSH fork](../internal/xssh/FORK.md). Updating
`golang.org/x/crypto` leaves the fork's source unchanged. When an SSH
advisory applies, review the upstream fix, port it to `internal/xssh` as
needed and test both paths. The version check in [test/upstream.sh](../test/upstream.sh)
only compares the recorded base with `go.mod`.

## Push a change to main

Push the exact commit to a work branch first. Pick a fresh name for each change.

```sh
git fetch origin main
git merge-base --is-ancestor origin/main HEAD
git push origin HEAD:refs/heads/checks/my-change
```

If the ancestry check fails, integrate the latest `main` before pushing.
Wait for the [Build workflow](https://github.com/argentumseven/gigaputty/actions/workflows/build.yml)
to pass for that commit. Then fast-forward `main` with the same commit.

```sh
git push origin HEAD:refs/heads/main
```

Any amended or rebased commit needs a new check. Never force-push.
After confirming the commit is on `main`, delete your temporary branch
with `git push origin --delete checks/my-change`. Branch and pull request
builds never publish. Dependabot updates run the full pull request build
once, skipping a duplicate push build.

## Publish a version

1. Include `docs/releases/vX.Y.Z.md` and update the default build version in
   `.github/workflows/build.yml` and `internal/pack/main.go` in the change above.
   Check README examples and versioned links in the notes.
2. Wait until the **main push** workflow completes successfully. Check the
   exact commit with `python3 build/release_guard.py --check-main`.
3. Replace `vX.Y.Z` with the new version and push the tag once.

   ```sh
   git tag -a vX.Y.Z -m "GigaPuTTY vX.Y.Z"
   git push origin refs/tags/vX.Y.Z
   ```

4. Keep `main` at this commit through publication. The tag workflow checks
   the owner, the tag, the successful build of the same commit on `main`,
   and the platform and window tests. It checks both refs again before
   publication. For transient runner problems, rerun failed jobs on the
   existing tag. For source changes, use a new version.
5. Check the [latest release](https://github.com/argentumseven/gigaputty/releases/latest)
   and its `SHA256SUMS.txt`. With a recent GitHub CLI, verify each download
   against the tag and commit, for example

   ```sh
   gh attestation verify GigaPuTTY.exe --repo argentumseven/gigaputty --source-ref refs/tags/vX.Y.Z --source-digest COMMIT_SHA --deny-self-hosted-runners
   ```

The README uses the stable release asset URLs. No separate binary commit
is needed. GitHub attests to the build's origin. Windows and macOS publisher
certificates are separate from this verification.
