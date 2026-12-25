#!/usr/bin/env python3
"""Unit tests for session_audit OpenCode payload attribution fix."""

from __future__ import annotations

import os
import sys
import unittest
from types import SimpleNamespace

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

import session_audit as sa  # noqa: E402


class FakeOpenCodeDB:
    """Exposes only the public iter_parts(session_id) contract like OpenCodeDB."""

    def __init__(self, parts: list[SimpleNamespace]) -> None:
        self._parts = parts
        self.called_with: list[str] = []

    def iter_parts(self, session_id: str):
        self.called_with.append(session_id)
        return iter(self._parts)


class SessionAuditAttributionTests(unittest.TestCase):
    def test_load_oc_full_parts_uses_public_iter_parts(self) -> None:
        p1 = SimpleNamespace(message_id="m1", type="tool", tool="bash", state={"output": "abc"})
        p2 = SimpleNamespace(message_id="m1", type="text", text="hello", state={})
        p3 = SimpleNamespace(message_id="m2", type="tool", tool="read", state={"output": "defgh"})
        db = FakeOpenCodeDB([p1, p2, p3])

        by_msg = sa._load_oc_full_parts_by_msg(db, "ses_1")
        self.assertEqual(db.called_with, ["ses_1"])
        self.assertIsNotNone(by_msg)
        self.assertEqual(len(by_msg["m1"]), 2)
        self.assertEqual(len(by_msg["m2"]), 1)
        self.assertEqual(by_msg["m2"][0].state["output"], "defgh")

    def test_oc_tool_payload_bytes_counts_output_content_and_metadata_fallbacks(self) -> None:
        p_direct = SimpleNamespace(
            tool="bash",
            state={"input": {"command": "ls"}, "output": "x" * 1200},
            raw={},
        )
        p_content = SimpleNamespace(
            tool="bash",
            state={
                "input": {"command": "cat a"},
                "content": [{"type": "text", "text": "y" * 800}, {"type": "text", "text": "z" * 400}],
            },
            raw={},
        )
        p_meta = SimpleNamespace(
            tool="read",
            state={"input": {"filePath": "a.md"}, "metadata": {"output": "m" * 600}},
            raw={},
        )
        p_err = SimpleNamespace(
            tool="bash",
            state={"input": {"command": "bad"}, "error": "e" * 300},
            raw={},
        )

        self.assertGreaterEqual(sa._oc_tool_payload_bytes(p_direct), 1200)
        self.assertGreaterEqual(sa._oc_tool_payload_bytes(p_content), 1200)
        self.assertGreaterEqual(sa._oc_tool_payload_bytes(p_meta), 600)
        self.assertGreaterEqual(sa._oc_tool_payload_bytes(p_err), 300)

    def test_io_unboxing_classifies_read_write_edit_subagent_and_repeat_bytes(self) -> None:
        io_aggs = {k: sa._new_io_stats() for k in ("opencode", "agy", "all")}
        seen_reads: set[str] = set()
        io_events: list[dict] = []
        meta = {"source": "opencode", "session_id": "ses_io", "turn": 0, "step": 1}

        # read with limit-only (no offset) >12KB -> read_unbounded_gt12k with no_offset flag
        p_read_limit = SimpleNamespace(
            tool="read",
            state={"input": {"path": "/mnt/d/a.md", "limit": 120}, "output": "a" * 15_000},
            raw={},
        )
        # repeat read of same file with offset+limit >12KB -> read_ranged_gt12k + read_repeat
        p_read_repeat = SimpleNamespace(
            tool="read",
            state={"input": {"path": "/mnt/d/a.md", "offset": 1, "limit": 130}, "output": "b" * 15_200},
            raw={},
        )
        # small read -> read_normal
        p_read_small = SimpleNamespace(
            tool="read",
            state={"input": {"path": "/mnt/d/small.md"}, "output": "c" * 2_000},
            raw={},
        )
        # write >8KB -> write_gt8k; write <=8KB -> write_normal
        p_write_big = SimpleNamespace(
            tool="write",
            state={"input": {"filePath": "/mnt/d/big.log", "content": "w" * 10_000}, "output": "ok"},
            raw={},
        )
        p_write_small = SimpleNamespace(
            tool="write",
            state={"input": {"filePath": "/mnt/d/small.log", "content": "s" * 2_000}, "output": "ok"},
            raw={},
        )
        # edit -> edit_args (oldString + newString)
        p_edit = SimpleNamespace(
            tool="edit",
            state={"input": {"filePath": "/mnt/d/a.md", "oldString": "x" * 1_500, "newString": "y" * 2_600}, "output": "ok"},
            raw={},
        )
        # subagent -> subagent_prompt (gt3k) + subagent_return
        p_sub = SimpleNamespace(
            tool="subagent",
            state={"input": {"description": "task", "prompt": "p" * 5_000}, "output": "r" * 500},
            raw={},
        )
        # shell clipped vs unclipped >12KB
        p_sh_clip = SimpleNamespace(
            tool="bash",
            state={"input": {"command": "git diff"}, "output": "[output-budget] clipped " + ("d" * 11_000)},
            raw={},
        )
        p_sh_big = SimpleNamespace(
            tool="bash",
            state={"input": {"command": "cat big"}, "output": "e" * 14_000},
            raw={},
        )
        # skill load
        p_skill = SimpleNamespace(
            tool="skill",
            state={"input": {"name": "site-records"}, "output": "k" * 4_500},
            raw={},
        )

        for p in (
            p_read_limit,
            p_read_repeat,
            p_read_small,
            p_write_big,
            p_write_small,
            p_edit,
            p_sub,
            p_sh_clip,
            p_sh_big,
            p_skill,
        ):
            sa._record_oc_io_part(io_aggs, p, seen_reads, io_events, meta)

        sa._record_io_text(io_aggs, "user_input", "u" * 5_000, io_events, meta)
        sa._record_io_text(io_aggs, "assistant_text", "t" * 3_000, io_events, meta)

        fin = sa._finalize_io_stats(io_aggs["opencode"])
        cats = fin["categories"]
        self.assertEqual(cats["read_unbounded_gt12k"]["calls"], 1)
        self.assertEqual(cats["read_unbounded_gt12k"]["bytes"], 15_000)
        self.assertEqual(cats["read_ranged_gt12k"]["calls"], 1)
        self.assertEqual(cats["read_ranged_gt12k"]["bytes"], 15_200)
        self.assertEqual(cats["read_normal"]["calls"], 1)
        self.assertEqual(cats["read_normal"]["bytes"], 2_000)
        self.assertEqual(fin["read_repeat"]["calls"], 1)
        self.assertGreaterEqual(fin["read_repeat"]["bytes"], 15_000)
        self.assertEqual(cats["write_gt8k"]["calls"], 1)
        self.assertEqual(cats["write_gt8k"]["bytes"], 10_000)
        self.assertEqual(cats["write_normal"]["calls"], 1)
        self.assertEqual(cats["write_normal"]["bytes"], 2_000)
        self.assertEqual(cats["edit_args"]["calls"], 1)
        self.assertEqual(cats["edit_args"]["bytes"], 4_100)
        self.assertEqual(cats["subagent_prompt"]["calls"], 1)
        self.assertEqual(cats["subagent_prompt"]["bytes"], 5_000)
        self.assertEqual(fin["subagent_prompt_gt3k"], 1)
        self.assertEqual(cats["subagent_return"]["calls"], 1)
        self.assertEqual(cats["subagent_return"]["bytes"], 500)
        self.assertEqual(cats["shell_clipped"]["calls"], 1)
        self.assertEqual(cats["shell_unclipped_gt12k"]["calls"], 1)
        self.assertEqual(cats["skill_load"]["calls"], 1)
        self.assertEqual(cats["user_input"]["bytes"], 5_000)
        self.assertEqual(fin["user_input_gt4k"], 1)
        self.assertEqual(cats["assistant_text"]["bytes"], 3_000)
        self.assertEqual(io_aggs["all"]["categories"]["read_unbounded_gt12k"]["calls"], 1)

        no_offset_ev = [e for e in io_events if e["kind"] == "read_unbounded_gt12k"]
        self.assertEqual(len(no_offset_ev), 1)
        self.assertIn("no_offset", no_offset_ev[0]["flags"])

        # subagent must classify as model_user_overhead
        b, _, _ = sa._classify_oc_tool_bucket(p_sub)
        self.assertEqual(b, "model_user_overhead")

    def test_io_top_events_ranks_descending_and_filters_small_noise(self) -> None:
        io_aggs = {k: sa._new_io_stats() for k in ("opencode", "agy", "all")}
        seen_reads: set[str] = set()
        io_events: list[dict] = []
        meta = {"source": "opencode", "session_id": "ses_top", "turn": 1, "step": 2}

        p_tiny_q = SimpleNamespace(
            tool="question",
            state={"input": {"questions": "ok"}, "output": "yes"},
            raw={},
        )
        p_small_r = SimpleNamespace(
            tool="read",
            state={"input": {"path": "/tmp/s.txt"}, "output": "x" * 1_500},
            raw={},
        )
        p_mid_w = SimpleNamespace(
            tool="write",
            state={"input": {"filePath": "/tmp/m.md", "content": "m" * 6_000}, "output": "ok"},
            raw={},
        )
        p_big_r = SimpleNamespace(
            tool="read",
            state={"input": {"path": "/tmp/b.md", "offset": 1, "limit": 120}, "output": "b" * 18_000},
            raw={},
        )
        for p in (p_tiny_q, p_small_r, p_mid_w, p_big_r):
            sa._record_oc_io_part(io_aggs, p, seen_reads, io_events, meta)

        io_events.sort(key=lambda e: e["bytes"], reverse=True)
        self.assertEqual(len(io_events), 2)
        self.assertEqual(io_events[0]["bytes"], 18_000)
        self.assertEqual(io_events[0]["kind"], "read_ranged_gt12k")
        self.assertEqual(io_events[0]["tool"], "read")
        self.assertIn("/tmp/b.md", io_events[0]["detail"])
        self.assertEqual(io_events[1]["bytes"], 6_000)
        self.assertEqual(io_events[1]["kind"], "write_normal")


if __name__ == "__main__":
    unittest.main()
