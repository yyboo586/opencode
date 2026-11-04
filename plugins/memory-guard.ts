// memory-guard — hard write gate for the whole .opencode memory tree (v1 + v2).
//
// Deterministic enforcement, not a prompt rule:
//   1. before any tool call, snapshot MEMORY.md / TOPICS.md plus mtime/size of
//      every memory document, and the content of the direct target when it is a
//      memory doc;
//   2. after the call, if anything changed, run memory-lint;
//   3. if the write introduced new index/schema errors, restore the snapshots
//      (index + direct target) and replace the tool result with the violations.
//
// Existing debt is recorded in .opencode/memory-lint-baseline.json the first
// time a repository is touched, so "enable first, clean later" works: old
// violations do not block, new ones do. Cleanup can prune the baseline with
// `memory-lint --repo <repo> --write-baseline`.
//
// This catches edit/write, shell redirection, and execute-based indirect writes
// because it compares file stamps around every tool call.

import { createHash } from "node:crypto";
import { execFileSync } from "node:child_process";
import {
  appendFileSync,
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { homedir } from "node:os";
import { dirname, isAbsolute, join } from "node:path";

const LINT_BIN =
  process.env.MEMORY_LINT_BIN ?? join(homedir(), ".config", "opencode", "bin", "memory-lint");
const BASELINE = "memory-lint-baseline.json";
const LOG = join(homedir(), ".local", "share", "opencode", "log", "memory-guard.log");
const MEMORY_DIRS = ["tracking", "memory", "archive"];

type Stamp = { mtime: number; size: number };

type Snapshot = {
  repo: string;
  memoryPath: string;
  content: string;
  hash: string;
  topicsPath: string;
  topicsContent: string;
  topicsHash: string;
  topicsExists: boolean;
  stamps: Record<string, Stamp>;
  target?: { path: string; content: string };
};

const snapshots = new Map<string, Snapshot>();
const baselineReady = new Set<string>();

function hash(s: string): string {
  return createHash("sha256").update(s).digest("hex");
}

/** Walk up from start until .opencode/MEMORY.md is found. */
function findRepo(start: string): string | null {
  let dir = start;
  for (;;) {
    if (existsSync(join(dir, ".opencode", "MEMORY.md"))) return dir;
    const parent = dirname(dir);
    if (parent === dir) return null;
    dir = parent;
  }
}

function log(line: string): void {
  try {
    mkdirSync(dirname(LOG), { recursive: true });
    appendFileSync(LOG, `${new Date().toISOString()} ${line}\n`);
  } catch {
    // Logging must never break the guard.
  }
}

type LintResult = {
  status: number;
  found?: boolean;
  new_errors?: number;
  new_issues?: Array<{ severity: string; code: string; path: string; line?: number; message: string }>;
};

function runLint(repo: string, writeBaseline = false): LintResult {
  const args = ["--repo", repo, "--json"];
  if (writeBaseline) args.push("--write-baseline");
  try {
    const out = execFileSync(LINT_BIN, args, { encoding: "utf8", timeout: 15_000 });
    return { status: 0, ...JSON.parse(out || "{}") };
  } catch (err: any) {
    const out = typeof err?.stdout === "string" ? err.stdout : err?.stdout?.toString?.("utf8");
    if (out) {
      try {
        return { status: err?.status ?? 1, ...JSON.parse(out) };
      } catch {
        // fall through
      }
    }
    return { status: err?.status ?? -1 };
  }
}

function ensureBaseline(repo: string): void {
  if (baselineReady.has(repo)) return;
  const path = join(repo, ".opencode", BASELINE);
  if (!existsSync(path)) {
    const res = runLint(repo, true);
    log(`baseline ${repo}: status=${res.status}`);
  }
  baselineReady.add(repo);
}

/** Absolute path of the file a tool is about to write, when it has one. */
function targetFor(input: any, fallback: string): string | null {
  const raw = input?.path ?? input?.filePath;
  if (typeof raw !== "string" || !raw) return null;
  return isAbsolute(raw) ? raw : join(fallback, raw);
}

/** mtime+size for every .md under the memory tree. */
function collectStamps(opencode: string): Record<string, Stamp> {
  const out: Record<string, Stamp> = {};
  const walk = (dir: string) => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) {
        if (entry.name === "node_modules") continue;
        walk(path);
      } else if (entry.name.endsWith(".md")) {
        try {
          const st = statSync(path);
          out[path] = { mtime: st.mtimeMs, size: st.size };
        } catch {
          // A file vanishing mid-scan is not an error.
        }
      }
    }
  };
  for (const name of MEMORY_DIRS) walk(join(opencode, name));
  return out;
}

function changedPaths(before: Record<string, Stamp>, after: Record<string, Stamp>): string[] {
  const keys = new Set([...Object.keys(before), ...Object.keys(after)]);
  const changed: string[] = [];
  for (const key of keys) {
    const a = before[key];
    const b = after[key];
    if (!a || !b || a.mtime !== b.mtime || a.size !== b.size) changed.push(key);
  }
  return changed;
}

function snapshot(id: string, targetPath: string | null, fallback: string): void {
  // Use the target's directory even when the file does not exist yet, so a new
  // document under the workspace root is checked against the workspace, not the
  // session cwd (which may be a repo that has its own MEMORY.md).
  const repo = findRepo(targetPath ? dirname(targetPath) : fallback);
  if (!repo) return;
  const memoryPath = join(repo, ".opencode", "MEMORY.md");
  ensureBaseline(repo);
  const content = readFileSync(memoryPath, "utf8");
  const topicsPath = join(repo, ".opencode", "TOPICS.md");
  const topicsExists = existsSync(topicsPath);
  const topicsContent = topicsExists ? readFileSync(topicsPath, "utf8") : "";
  const snap: Snapshot = {
    repo,
    memoryPath,
    content,
    hash: hash(content),
    topicsPath,
    topicsContent,
    topicsHash: hash(topicsContent),
    topicsExists,
    stamps: collectStamps(join(repo, ".opencode")),
  };
  const opencode = join(repo, ".opencode");
  if (targetPath && targetPath.startsWith(opencode) && targetPath.endsWith(".md") && existsSync(targetPath)) {
    snap.target = { path: targetPath, content: readFileSync(targetPath, "utf8") };
  }
  snapshots.set(id, snap);
}

function violationText(res: LintResult): string {
  const list = (res.new_issues ?? [])
    .filter((i) => i.severity === "error")
    .slice(0, 12)
    .map((i) => `- ${i.code} ${i.path}${i.line ? `:${i.line}` : ""} — ${i.message}`)
    .join("\n");
  return (
    `[memory-guard] 记忆文档写入被拒绝：新增 ${res.new_errors ?? 0} 个错误，已回滚 MEMORY.md / TOPICS.md / 直接写入目标；shell 的 mv/rm 不在回滚范围，文件需手动修正。\n` +
    list +
    `\n修复后再写；历史欠账见 .opencode/${BASELINE}。` +
    `\n规则：tracking 放任务与探索中的主题笔记（note）；memory 放成熟主题（knowledge/howto）；终态任务/笔记移 archive/tracking/ 或 /tmp；frontmatter 必填 title/type/topic/status/date/updated/repo/summary；同一 topic 只留 1 篇 active task + 1 篇 active note。`
  );
}

function validate(id: string): string | null {
  const snap = snapshots.get(id);
  if (!snap) return null;
  snapshots.delete(id);

  const opencode = join(snap.repo, ".opencode");
  const memoryChanged = existsSync(snap.memoryPath) && hash(readFileSync(snap.memoryPath, "utf8")) !== snap.hash;
  const topicsChanged = snap.topicsExists
    ? !existsSync(snap.topicsPath) || hash(readFileSync(snap.topicsPath, "utf8")) !== snap.topicsHash
    : existsSync(snap.topicsPath);
  const changed = changedPaths(snap.stamps, collectStamps(opencode));
  if (!memoryChanged && !topicsChanged && changed.length === 0) return null;

  const res = runLint(snap.repo);
  if (res.status === 0) return null;

  if (res.status === 1 && (res.new_errors ?? 0) > 0) {
    if (memoryChanged) writeFileSync(snap.memoryPath, snap.content);
    if (topicsChanged) writeFileSync(snap.topicsPath, snap.topicsContent);
    if (snap.target && changed.includes(snap.target.path)) {
      writeFileSync(snap.target.path, snap.target.content);
    }
    log(`blocked ${snap.repo}: new_errors=${res.new_errors} changed=${changed.length}`);
    return violationText(res);
  }
  if (res.status !== 0) {
    if (memoryChanged) writeFileSync(snap.memoryPath, snap.content);
    if (topicsChanged) writeFileSync(snap.topicsPath, snap.topicsContent);
    log(`blocked ${snap.repo}: linter status=${res.status}`);
    return `[memory-guard] memory-lint 失败（status=${res.status}），已回滚 MEMORY.md / TOPICS.md；shell 的 mv/rm 未回滚。先修 linter 再写。`;
  }
  return null;
}

export default {
  id: "memory-guard",

  // ── v2: hook registration ──
  async setup(ctx: any) {
    const base = ctx.location?.directory ?? process.cwd();
    await ctx.tool.hook("execute.before", (event: any) => {
      const id = event.id ?? `${event.sessionID}:${event.tool}`;
      snapshot(id, targetFor(event.input, base), base);
    });
    await ctx.tool.hook("execute.after", (event: any) => {
      const id = event.id ?? `${event.sessionID}:${event.tool}`;
      const message = validate(id);
      if (!message) return;
      const content = event.result?.content;
      const next =
        typeof content === "string"
          ? content + "\n\n" + message
          : [...(content ?? []), { type: "text", text: message }];
      event.result = { ...event.result, content: next };
    });
  },

  // ── v1: hook object ──
  async server({ directory }: { directory: string }) {
    return {
      "tool.execute.before": async (input: any) => {
        snapshot(input.callID, targetFor(input.args, directory), directory);
      },
      "tool.execute.after": async (input: any, output: any) => {
        const message = validate(input.callID);
        if (!message) return;
        output.output = (output.output ?? "") + "\n\n" + message;
      },
    };
  },
};
