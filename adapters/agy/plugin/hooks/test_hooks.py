#!/usr/bin/env python3
"""Unit tests for safety_guard.py and memory_guard.py."""

from __future__ import annotations

import json
import os
import stat
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import memory_guard
import safety_guard


class SafetyGuardReadTests(unittest.TestCase):
    def _eval_read(self, path: str) -> dict:
        return safety_guard.evaluate({"toolCall": {"name": "read_file", "args": {"Path": path}}})

    def test_denies_sensitive_files(self) -> None:
        for path in [
            "/etc/ssl/server.pem",
            "/mnt/d/platform/cert/private.key",
            "/mnt/d/platform/app/.env",
            "/mnt/d/platform/app/.env.local",
            "/mnt/d/platform/app/.env.production",
            "/mnt/d/platform/app/service.env.prod",
            "/mnt/d/platform/app/CERT.PEM",
        ]:
            res = self._eval_read(path)
            self.assertEqual(res["decision"], "deny", f"expected deny for {path}")
            self.assertTrue(res.get("reason"))

    def test_allows_env_example_and_normal_files(self) -> None:
        for path in [
            "/mnt/d/platform/app/.env.example",
            "/mnt/d/platform/app/service.env.example",
            "/mnt/d/platform/app/config.yaml",
            "/mnt/d/platform/app/environment.go",
            "/mnt/d/platform/app/README.md",
        ]:
            res = self._eval_read(path)
            self.assertEqual(res["decision"], "allow", f"expected allow for {path}")


class SafetyGuardCommandTests(unittest.TestCase):
    def _eval_cmd(self, cmd: str) -> dict:
        return safety_guard.evaluate(
            {"toolCall": {"name": "run_command", "args": {"CommandLine": cmd}}}
        )

    def test_denies_rm_push_stash_direct_and_compound(self) -> None:
        for cmd in [
            "rm foo.txt",
            "rm -rf /tmp/test",
            "/bin/rm -f bar",
            "cd /mnt/d/platform/rbiotserver && rm -f tmp.log",
            "echo ok; rm a.txt",
            "timeout 10 rm a.txt",
            "sudo rm -f a.txt",
            "bash -c 'echo hi && rm foo'",
            "git push",
            "git push origin master",
            "git -C /mnt/d/platform/rbiotserver push origin main",
            "git status && git push",
            "git stash",
            "git stash pop",
            "git -C /mnt/d/platform/rbEdgeServer stash push -m wip",
        ]:
            res = self._eval_cmd(cmd)
            self.assertEqual(res["decision"], "deny", f"expected deny for: {cmd}")
            self.assertTrue(res.get("reason"))

    def test_allows_safe_commands_and_docker_rm(self) -> None:
        for cmd in [
            "mv foo.txt /tmp/foo.txt",
            "git status --porcelain",
            "git diff --cached",
            "git -C /mnt/d/platform/rbiotserver log -n 5",
            "echo 'do not use rm or git push'",
            "grep -rn 'git push' /mnt/d/platform/Practice",
            "docker rm rbedgeserver-local",
            "ls -la 2>&1 | head -n 20",
        ]:
            res = self._eval_cmd(cmd)
            self.assertEqual(res["decision"], "allow", f"expected allow for: {cmd}")


class MemoryGuardTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name) / "repo"
        self.art = Path(self.tmp.name) / "artifacts"
        (self.root / ".opencode" / "tracking").mkdir(parents=True)
        (self.root / ".opencode" / "MEMORY.md").write_text("# Memory\n", encoding="utf-8")
        (self.root / ".opencode" / "memory-lint-baseline.json").write_text("{}", encoding="utf-8")
        (self.root / ".opencode" / "tracking" / "a.md").write_text("# a\n", encoding="utf-8")

    def tearDown(self) -> None:
        self.tmp.cleanup()

    def _base_payload(self) -> dict:
        return {
            "conversationId": "conv-123",
            "artifactDirectoryPath": str(self.art),
            "cwd": str(self.root),
            "toolCall": {
                "id": "t1",
                "name": "edit_file",
                "args": {"Path": str(self.root / ".opencode" / "tracking" / "a.md")},
            },
        }

    def test_no_change_does_not_invoke_lint(self) -> None:
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            with mock.patch.object(memory_guard, "run_lint") as m_lint:
                self.assertEqual(memory_guard.handle_pre(self._base_payload()), {})
                self.assertEqual(memory_guard.handle_post(self._base_payload()), {})
                m_lint.assert_not_called()

    def test_change_with_lint_errors_injects_system_message_once(self) -> None:
        fake_res = {
            "status": 1,
            "new_errors": 1,
            "new_issues": [
                {
                    "severity": "error",
                    "code": "orphan_doc",
                    "path": "tracking/b.md",
                    "message": "not indexed in MEMORY.md",
                }
            ],
        }
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            self.assertEqual(memory_guard.handle_pre(self._base_payload()), {})
            # Simulate a memory doc write
            (self.root / ".opencode" / "tracking" / "b.md").write_text("# b\n", encoding="utf-8")
            with mock.patch.object(memory_guard, "run_lint", return_value=fake_res) as m_lint:
                out = memory_guard.handle_post(self._base_payload())
                m_lint.assert_called_once_with(str(self.root.resolve()))
                steps = out.get("injectSteps")
                self.assertIsInstance(steps, list)
                msg = steps[0]["systemMessage"]["systemMessage"]
                self.assertIn("[memory-guard]", msg)
                self.assertIn("orphan_doc", msg)
                # Snapshot consumed: second post is a no-op
                self.assertEqual(memory_guard.handle_post(self._base_payload()), {})

    def test_parallel_pre_keeps_earliest_snapshot(self) -> None:
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            memory_guard.handle_pre(self._base_payload())
            # Modify file before second pre call in same batch
            (self.root / ".opencode" / "tracking" / "a.md").write_text("# changed\n", encoding="utf-8")
            memory_guard.handle_pre(self._base_payload())
            with mock.patch.object(memory_guard, "run_lint", return_value={"status": 0}) as m_lint:
                out = memory_guard.handle_post(self._base_payload())
                self.assertEqual(out, {})
                m_lint.assert_called_once()

    def _cmd_payload(self, cmd: str) -> dict:
        return {
            "conversationId": "conv-123",
            "artifactDirectoryPath": str(self.art),
            "cwd": str(self.root),
            "toolCall": {
                "id": "t-cmd",
                "name": "run_command",
                "args": {"CommandLine": cmd},
            },
        }

    def test_readonly_run_command_skips_snapshot_and_lint(self) -> None:
        readonly_cmds = [
            "git status",
            f"timeout 15 git -C {self.root} diff --stat",
            f"cd {self.root} && rg '# ' . | head -n 20",
            "ls -la 2>&1 | head",
            "grep 'a > b' f 2>/dev/null",
            f"find {self.root} -name '*.md'",
            "docker ps",
            "wc -c README.md",
            "echo ok && git log -n 5",
            "date +%F",
            "env",
            "sort -u a.txt",
            "git diff -- foo.md",
        ]
        snap_path = memory_guard.snapshot_file_for(self._cmd_payload("git status"))
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            with (
                mock.patch.object(memory_guard, "snapshot_root") as m_snap,
                mock.patch.object(memory_guard, "collect_stamps") as m_stamps,
                mock.patch.object(memory_guard, "run_lint") as m_lint,
            ):
                for cmd in readonly_cmds:
                    self.assertTrue(
                        memory_guard.is_readonly_command(cmd), f"expected readonly: {cmd}"
                    )
                    payload = self._cmd_payload(cmd)
                    self.assertEqual(memory_guard.handle_pre(payload), {})
                    self.assertEqual(memory_guard.handle_post(payload), {})
                self.assertFalse(snap_path.exists())
                m_snap.assert_not_called()
                m_stamps.assert_not_called()
                m_lint.assert_not_called()

    def test_non_readonly_run_command_creates_snapshot(self) -> None:
        unsafe_cmds = [
            "echo hi > a.md",
            "echo hi >> MEMORY.md",
            "echo hi | tee b.md",
            "mv a.md b.md",
            "python3 -c 'print(1)'",
            "bash -c 'git status'",
            "git commit -m test",
            "git checkout -- a.md",
            "git diff --output=a.md",
            "git diff -o a.md",
            "find . -delete",
            "find . -exec ls {} +",
            "sort -o out.txt in.txt",
            "sort -uo a.md b.md",
            "date -s '2026-01-01'",
            "echo $(touch a)",
            "echo `touch a`",
            'echo "$(touch a)"',
            "git status && touch a.md",
            "sed -i 's/a/b/' a.md",
            "docker exec c ls",
            "echo 'unclosed quote",
            "cat <(echo hi)",
            "cat 3<>a.md",
            "ls 2>err.log",
            "ls 2>/dev/null2",
            "env touch a.md",
            "",
        ]
        snap_path = memory_guard.snapshot_file_for(self._cmd_payload("mv a b"))
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            for cmd in unsafe_cmds:
                self.assertFalse(
                    memory_guard.is_readonly_command(cmd), f"expected non-readonly: {cmd}"
                )
                payload = self._cmd_payload(cmd)
                self.assertEqual(memory_guard.handle_pre(payload), {})
                self.assertTrue(snap_path.is_file(), f"expected snapshot for: {cmd}")
                snap_path.unlink(missing_ok=True)

    def test_mixed_readonly_then_write_still_triggers_lint(self) -> None:
        with mock.patch.dict(os.environ, {"MEMORY_GUARD_ROOTS": str(self.root)}):
            self.assertEqual(memory_guard.handle_pre(self._cmd_payload("git status")), {})
            self.assertEqual(memory_guard.handle_pre(self._base_payload()), {})
            (self.root / ".opencode" / "tracking" / "new.md").write_text("# new\n", encoding="utf-8")
            with mock.patch.object(memory_guard, "run_lint", return_value={"status": 0}) as m_lint:
                self.assertEqual(memory_guard.handle_post(self._base_payload()), {})
                m_lint.assert_called_once_with(str(self.root.resolve()))


if __name__ == "__main__":
    unittest.main()
