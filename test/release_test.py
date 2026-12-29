import io
import unittest
from contextlib import redirect_stdout
from unittest.mock import patch

from build import github_settings as settings
from build import release_guard as guard


SHA = "a" * 40
OTHER = "b" * 40


class ReleaseGuard(unittest.TestCase):
    def setUp(self):
        self.run_data = dict(id=234, event="push", head_sha=SHA, head_branch="main",
                             path=guard.WORKFLOW, status="completed", conclusion="success",
                             head_repository={"full_name": guard.REPO})
        self.job = dict(head_sha=SHA, name="validation", status="completed", conclusion="success")
        self.answers = {
            "commits/refs/heads/main": {"sha": SHA},
            "commits/refs/tags/v0.1.10": {"sha": SHA},
            f"actions/workflows/build.yml/runs?branch=main&event=push&head_sha={SHA}&per_page=1":
                {"workflow_runs": [self.run_data]},
            "actions/runs/234/jobs?filter=latest&per_page=100": {"jobs": [self.job]},
        }
        self.event = dict(GITHUB_REPOSITORY=guard.REPO, GITHUB_EVENT_NAME="push", GITHUB_SHA=SHA,
                          GITHUB_ACTOR="argentumseven", GITHUB_TRIGGERING_ACTOR="argentumseven",
                          GITHUB_REF_NAME="v0.1.10", GITHUB_REF="refs/tags/v0.1.10")
        mock = patch.object(guard, "api", side_effect=self.answers.__getitem__)
        mock.start()
        self.addCleanup(mock.stop)

    def test_owner_can_release_validated_main(self):
        with redirect_stdout(io.StringIO()), patch.object(guard.Path, "is_file", return_value=True), \
                patch.object(guard.Path, "is_symlink", return_value=False), patch.object(guard.Path, "stat"):
            guard.check_tag(self.event, SHA)
            guard.check_main(SHA)

    def test_tag_must_be_owner_push_of_exact_commit(self):
        for field, bad in [("GITHUB_ACTOR", "other"), ("GITHUB_TRIGGERING_ACTOR", "other"),
                           ("GITHUB_REPOSITORY", "other/repo"), ("GITHUB_EVENT_NAME", "pull_request"),
                           ("GITHUB_REF", "refs/heads/v0.1.10"), ("GITHUB_REF_NAME", "v1/invalid"),
                           ("GITHUB_SHA", OTHER)]:
            with self.subTest(field=field), self.assertRaises(SystemExit):
                guard.check_tag({**self.event, field: bad}, SHA)
        self.answers["commits/refs/tags/v0.1.10"]["sha"] = OTHER
        with self.assertRaises(SystemExit):
            guard.check_tag(self.event, SHA)

    def test_moved_main_or_missing_build(self):
        with self.assertRaises(SystemExit):
            guard.check_main(OTHER)
        for response in self.answers.values():
            if "workflow_runs" in response:
                response["workflow_runs"].clear()
        with self.assertRaises(SystemExit):
            guard.check_main(SHA)

    def test_wrong_or_unsuccessful_run_never_counts(self):
        for field, value in [("event", "pull_request"), ("head_branch", "work"), ("head_sha", OTHER),
                             ("head_repository", {"full_name": "fork/copy"}), ("path", "fake.yml"),
                             ("status", "in_progress"), ("conclusion", "failure")]:
            with self.subTest(field=field), patch.dict(self.run_data, {field: value}), self.assertRaises(SystemExit):
                guard.check_main(SHA)

    def test_validation_job_must_have_passed(self):
        for key, bad in [("head_sha", OTHER), ("name", "other"), ("status", "queued"),
                         ("conclusion", "skipped"), ("conclusion", "cancelled"), ("conclusion", "failure")]:
            with self.subTest(key=key, bad=bad), patch.dict(self.job, {key: bad}), self.assertRaises(SystemExit):
                guard.check_main(SHA)


class GitHubSettings(unittest.TestCase):
    def test_windows_install_before_path_refresh(self):
        with patch.object(settings.sys, "platform", "win32"), \
                patch.dict(settings.os.environ, {"ProgramW6432": "/example"}, clear=True), \
                patch.object(settings.Path, "is_file", return_value=True), \
                patch.object(settings.shutil, "which", return_value=None):
            self.assertEqual(settings.Path(settings.find_gh()),
                             settings.Path("/example") / "GitHub CLI" / "gh.exe")

    def test_windows_missing_cli_has_install_instructions(self):
        with patch.object(settings.sys, "platform", "win32"), \
                patch.dict(settings.os.environ, {}, clear=True), \
                patch.object(settings.shutil, "which", return_value=None), \
                self.assertRaisesRegex(SystemExit, "winget install --id GitHub.cli"):
            settings.find_gh()

    def test_owner_cannot_bypass_history_or_validation(self):
        rules = {p["target"]: p for p in settings.POLICIES if not p["bypass_actors"]}
        self.assertEqual({r["type"] for r in rules["tag"]["rules"]}, {"update", "deletion"})
        main = {r["type"]: r for r in rules["branch"]["rules"]}
        self.assertEqual(set(main), {"non_fast_forward", "deletion", "required_status_checks"})
        self.assertEqual(main["required_status_checks"]["parameters"]["required_status_checks"],
                         [{"context": "validation", "integration_id": 15368}])
        owner = [p for p in settings.POLICIES if p["bypass_actors"]]
        self.assertEqual({p["target"]: p["rules"] for p in owner},
                         {"branch": [{"type": "update"}], "tag": [{"type": "creation"}]})
        for p in owner:
            self.assertEqual(p["bypass_actors"], [
                {"actor_type": "User", "actor_id": settings.OWNER_ID, "bypass_mode": "always"}])

    def test_leave_mismatched_rules_untouched(self):
        wanted = settings.POLICIES[0]
        actual = {**wanted, "id": 12, "enforcement": "disabled"}
        with patch.object(settings, "repo", return_value=actual) as api, self.assertRaises(RuntimeError):
            settings.ensure_policy(wanted, [actual], True)
        api.assert_called_once_with("/rulesets/12")

    def test_verify_policy_after_creation_and_keep_on_rerun(self):
        wanted = settings.POLICIES[1]
        existing = {**wanted, "id": 14}
        with patch.object(settings, "repo", return_value=existing) as api:
            settings.ensure_policy(wanted, [], True)
            self.assertEqual(api.call_count, 2)
            api.assert_called_with("/rulesets/14")
            api.reset_mock()
            settings.ensure_policy(wanted, [existing], True)
            api.assert_called_once_with("/rulesets/14")
