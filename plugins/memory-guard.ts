// memory-guard — write checker for the whole .opencode memory tree (v1 + v2).
//
// Deterministic feedback, not a prompt rule:
//   1. before any tool call, snapshot MEMORY.md hash plus mtime/size of every
//      memory document;
//   2. after the call, if anything changed, run memory-lint;
//   3. if the write introduced new index/schema errors, append violations to
//      the tool result. Files are NOT rolled back: auto-restore can clobber
//      concurrent sessions or resurrect content the user intentionally removed.
//
// Existing debt is recorded in .opencode/memory-lint-baseline.json the first
// time a repository is touched, so "enable first, clean later" works: old
// violations do not count as new, new ones do. Cleanup can prune the baseline
// with `memory-lint --repo <repo> --write-baseline`.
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
} from "node:fs";
import { homedir } from "node:os";
import { delimiter, dirname, isAbsolute, join, resolve } from "node:path";

const HOME = homedir();
const LINT_BIN =
  process.env.MEMORY_LINT_BIN ?? join(HOME, ".config", "opencode", "bin", "memory-lint");
const BASELINE = "memory-lint-baseline.json";
const LOG = join(HOME, ".local", "share", "opencode", "log", "memory-guard.log");
const MEMORY_DIRS = ["tracking", "memory", "archive"];

// Default roots mirror workspace README「记忆根」; MEMORY_GUARD_ROOTS (path-delimiter
// separated) overrides them for tests or workspace relocation.
function configuredRoots(): string[] {
  const raw = process.env.MEMORY_GUARD_ROOTS;
  if (raw) {
    return raw
      .split(delimiter)
      .map((p) => p.trim())
      .filter(Boolean);
  }
  const workspace =
    process.env.OPENCODE_WORKSPACE ?? (existsSync("/mnt/d/platform") ? "/mnt/d/platform" : join(HOME, "platform"));
  return [
    join(HOME, ".config", "opencode", "workspaces"),
    join(workspace, "Deployment"),
    join(workspace, "Practice"),
  ];
}

type Stamp = { mtime: number; size: number };

type RootSnapshot = {
  repo: string;
  memoryPath: string;
  hash: string;
  stamps: Record<string, Stamp>;
};

type Snapshot = {
  roots: RootSnapshot[];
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
  // Check all configured memory roots plus the repo discovered from the direct
  // target (or cwd fallback), so shell writes and cross-root edits are covered.
  const discovered = findRepo(targetPath ? dirname(targetPath) : fallback);
  const candidates = [...configuredRoots()];
  if (discovered) candidates.push(discovered);

  const entry = snapshots.get(id) ?? { roots: [] };
  const seen = new Set(entry.roots.map((r) => r.repo));
  for (const raw of candidates) {
    const repo = resolve(raw);
    if (seen.has(repo)) continue;
    const memoryPath = join(repo, ".opencode", "MEMORY.md");
    if (!existsSync(memoryPath)) continue;
    ensureBaseline(repo);
    entry.roots.push({
      repo,
      memoryPath,
      hash: hash(readFileSync(memoryPath, "utf8")),
      stamps: collectStamps(join(repo, ".opencode")),
    });
    seen.add(repo);
  }
  if (entry.roots.length > 0) snapshots.set(id, entry);
}

function violationText(repo: string, res: LintResult): string {
  const list = (res.new_issues ?? [])
    .filter((i) => i.severity === "error")
    .slice(0, 12)
    .map((i) => `- ${i.code} ${i.path}${i.line ? `:${i.line}` : ""} — ${i.message}`)
    .join("\n");
  return (
    `[memory-guard] 记忆文档校验失败（${repo}）：新增 ${res.new_errors ?? 0} 个错误（未自动回滚文件，请修正后重跑 memory-lint）。\n` +
    list +
    `\n历史欠账见 .opencode/${BASELINE}。` +
    `\n规则：tracking 放任务与探索中的主题笔记（note）；memory 放成熟主题（knowledge/howto）；终态任务/笔记移 archive/tracking/ 或 /tmp；frontmatter 必填 title/type/date/repo；同一 topic 只留 1 篇 active task + 1 篇 active note。`
  );
}

function validate(id: string): string | null {
  const snap = snapshots.get(id);
  if (!snap) return null;
  snapshots.delete(id);

  const messages: string[] = [];
  for (const root of snap.roots) {
    const opencode = join(root.repo, ".opencode");
    const memoryChanged = existsSync(root.memoryPath) && hash(readFileSync(root.memoryPath, "utf8")) !== root.hash;
    const changed = changedPaths(root.stamps, collectStamps(opencode));
    if (!memoryChanged && changed.length === 0) continue;

    const res = runLint(root.repo);
    if (res.status === 0) continue;

    if (res.status === 1 && (res.new_errors ?? 0) > 0) {
      log(`violation ${root.repo}: new_errors=${res.new_errors} changed=${changed.length}`);
      messages.push(violationText(root.repo, res));
      continue;
    }
    if (res.status !== 0) {
      log(`violation ${root.repo}: linter status=${res.status}`);
      messages.push(
        `[memory-guard] memory-lint 失败（${root.repo}, status=${res.status}）；未自动回滚文件，先修 linter 再继续。`,
      );
    }
  }
  return messages.length > 0 ? messages.join("\n\n") : null;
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
