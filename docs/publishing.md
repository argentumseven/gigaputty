# Publishing GigaPuTTY

Use the owner's GitHub account. No second reviewer, long-lived release token or
private signing key is required. Use Git, Python 3 and the GitHub CLI (`gh`).
Run the commands from the repository root.

## One-time GitHub settings

Review [the settings script](../build/github_settings.py) in a trusted checkout.
Run it on a computer where `gh` is signed in as the repository owner with
**Administration** access. GitHub App connections can allow pushes but deny
settings changes. Keep admin credentials out of the repository and Actions.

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
It does not change already published assets. Weekly dependency updates are
configured separately in [Dependabot](../.github/dependabot.yml).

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
A branch push runs tests and builds packages without publishing.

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
