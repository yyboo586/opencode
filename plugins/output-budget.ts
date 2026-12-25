// output-budget — deterministic tool output clipping and Markdown TOC guard.
//
// Enforces context-window budgets on tool outputs before they enter the LLM context:
//   - bash/shell/grep: >12KB or >200 lines (per-line cap 2KB, UTF-8 safe) -> head+tail clip
//     with lossless raw output saved to /tmp/opencode/clipped/<ts>-<id>.txt
//   - read (no explicit offset; limit-only counts as reading from line 1):
//       * file inside dumpDir -> refused with compact dump_guard hint (no second dump)
//       * >16KB .md with >=2 headings -> compact Markdown TOC (L<start>-L<end>, no dump)
//       * >16KB otherwise -> head+tail clip (per-line cap 2KB, no dump; original is on disk)
//   - read with explicit offset -> exempt (pass-through)
//     (override dumpDir with OUTPUT_BUDGET_DUMP_DIR).
//
// Dual v2 `setup(ctx)` + v1 `server()` export contract matching `memory-guard.ts`.

import { mkdirSync, writeFileSync } from "node:fs";
import { isAbsolute, join, relative, resolve } from "node:path";

const DEFAULT_DUMP_DIR = process.env.OUTPUT_BUDGET_DUMP_DIR ?? "/tmp/opencode/clipped";
const DEFAULT_SHELL_MAX_BYTES = 12_000;
const DEFAULT_SHELL_MAX_LINES = 200;
const DEFAULT_READ_MAX_BYTES = 16_000;
const DEFAULT_MAX_LINE_BYTES = 2_000;
const MAX_TOC_ENTRIES = 40;
const SHELL_TOOLS = new Set(["bash", "shell", "grep"]);

export type TocEntry = {
  level: number;
  heading: string;
  startLine: number;
  endLine: number;
  lines: number;
  bytes: number;
};

export type ClipOptions = {
  dumpDir?: string;
  callID?: string;
  shellMaxBytes?: number;
  shellMaxLines?: number;
  readMaxBytes?: number;
  maxLineBytes?: number;
};

export type ClipResult = {
  clipped: boolean;
  text: string;
  dumpPath?: string;
  mode?: "passthrough" | "toc" | "head_tail" | "dump_guard";
};

function byteLen(s: string): number {
  return Buffer.byteLength(s, "utf8");
}

function truncateUtf8(s: string, maxBytes: number): string {
  if (byteLen(s) <= maxBytes) return s;
  let used = 0;
  let end = 0;
  for (let i = 0; i < s.length; ) {
    const cp = s.codePointAt(i)!;
    const step = cp > 0xffff ? 2 : 1;
    const chBytes = cp <= 0x7f ? 1 : cp <= 0x7ff ? 2 : cp <= 0xffff ? 3 : 4;
    if (used + chBytes > maxBytes) break;
    used += chBytes;
    end = i + step;
    i += step;
  }
  return s.slice(0, end);
}

function clampLine(line: string, maxLineBytes: number): string {
  if (byteLen(line) <= maxLineBytes) return line;
  const omitted = byteLen(line) - maxLineBytes;
  return `${truncateUtf8(line, maxLineBytes)} ...[line truncated, +${omitted}B]`;
}

function stripLineNumberPrefix(line: string): string {
  // Support raw markdown, OpenCode `00001| heading`, and `1: heading` formats.
  return line.replace(/^\s*\d+(?:\|\s?|:\s?)/, "");
}

function sanitizeId(raw: string | undefined): string {
  const base = (raw ?? "call").replace(/[^A-Za-z0-9._-]+/g, "_").replace(/^_+|_+$/g, "");
  return (base || "call").slice(0, 64);
}

function fmtSize(bytes: number): string {
  return bytes >= 1024 ? `${(bytes / 1024).toFixed(1)}KB` : `${bytes}B`;
}

function saveDump(raw: string, dumpDir: string, callID?: string): { path?: string; error?: string } {
  const ts = new Date().toISOString().replace(/[-:T.]/g, "").slice(0, 14);
  const rand = Math.random().toString(36).slice(2, 6);
  const filePath = join(dumpDir, `${ts}-${sanitizeId(callID)}-${rand}.txt`);
  try {
    mkdirSync(dumpDir, { recursive: true });
    writeFileSync(filePath, raw, "utf8");
    return { path: filePath };
  } catch (err: any) {
    return { error: err?.message ? String(err.message) : String(err) };
  }
}

export function extractMarkdownToc(text: string): TocEntry[] {
  const lines = text.split(/\r?\n/);
  const headings: Array<{ idx: number; level: number; heading: string }> = [];
  let inFence = false;
  let fenceChar = "";

  for (let i = 0; i < lines.length; i++) {
    const content = stripLineNumberPrefix(lines[i]);
    const fenceMatch = content.match(/^\s*(`{3,}|~{3,})/);
    if (fenceMatch) {
      const marker = fenceMatch[1][0];
      if (!inFence) {
        inFence = true;
        fenceChar = marker;
      } else if (marker === fenceChar) {
        inFence = false;
        fenceChar = "";
      }
      continue;
    }
    if (inFence) continue;
    const hMatch = content.match(/^(#{1,4})\s+(.+?)\s*$/);
    if (hMatch) {
      const level = hMatch[1].length;
      const heading = `${hMatch[1]} ${hMatch[2]}`.trim();
      headings.push({ idx: i, level, heading });
    }
  }

  // Compute byte cumulative offsets once for O(1) section sizing.
  const lineBytes = lines.map((l) => byteLen(stripLineNumberPrefix(l)) + 1);
  const prefix = new Array<number>(lines.length + 1);
  prefix[0] = 0;
  for (let i = 0; i < lines.length; i++) {
    prefix[i + 1] = prefix[i] + lineBytes[i];
  }

  const entries: TocEntry[] = [];
  for (let i = 0; i < headings.length; i++) {
    const cur = headings[i];
    // End at the next heading of same or higher level, or end of file.
    let endIdx = lines.length;
    for (let j = i + 1; j < headings.length; j++) {
      if (headings[j].level <= cur.level) {
        endIdx = headings[j].idx;
        break;
      }
    }
    const startLine = cur.idx + 1;
    const endLine = Math.max(startLine, endIdx);
    const bytes = Math.max(0, prefix[endLine] - prefix[cur.idx]);
    entries.push({
      level: cur.level,
      heading: cur.heading,
      startLine,
      endLine,
      lines: endLine - startLine + 1,
      bytes,
    });
  }
  return entries;
}

function headTailClip(
  raw: string,
  maxBytes: number,
  maxLines: number,
  maxLineBytes: number,
  dumpLine: string,
): string {
  const origBytes = byteLen(raw);
  const rawLines = raw.split(/\r?\n/);
  const totalLines = rawLines.length;
  const clampedLines = rawLines.map((l) => clampLine(l, maxLineBytes));

  const footerReserve = byteLen(dumpLine) + 220;
  const bodyBudget = Math.max(1000, maxBytes - footerReserve);
  const headBudget = Math.floor(bodyBudget * 0.65);
  const tailBudget = Math.floor(bodyBudget * 0.35);

  const headMaxLines = Math.max(10, Math.floor(maxLines * 0.65));
  const tailMaxLines = Math.max(5, maxLines - headMaxLines);

  const head: string[] = [];
  let headBytes = 0;
  for (let i = 0; i < clampedLines.length && head.length < headMaxLines; i++) {
    const l = clampedLines[i];
    const lb = byteLen(l) + 1;
    if (head.length > 0 && headBytes + lb > headBudget) break;
    head.push(l);
    headBytes += lb;
  }

  const tailRev: string[] = [];
  let tailBytes = 0;
  for (let i = clampedLines.length - 1; i >= head.length && tailRev.length < tailMaxLines; i--) {
    const l = clampedLines[i];
    const lb = byteLen(l) + 1;
    if (tailRev.length > 0 && tailBytes + lb > tailBudget) break;
    tailRev.push(l);
    tailBytes += lb;
  }
  tailRev.reverse();

  const omittedLines = Math.max(0, totalLines - head.length - tailRev.length);
  const parts: string[] = [];
  parts.push(...head);
  if (omittedLines > 0) {
    parts.push(`\n... [${omittedLines} lines omitted of ${totalLines} total, raw=${fmtSize(origBytes)}] ...\n`);
  }
  if (tailRev.length > 0) {
    parts.push(...tailRev);
  }
  parts.push(
    `\n[output-budget] clipped raw=${fmtSize(origBytes)} (${totalLines}L) -> ${fmtSize(byteLen(parts.join("\n")))}; ${dumpLine}`,
  );
  return parts.join("\n");
}

function getFilePath(args: Record<string, unknown>): string {
  const fp = args.filePath ?? args.file_path ?? args.path ?? "";
  return typeof fp === "string" ? fp : "";
}

function hasReadRange(args: Record<string, unknown>): boolean {
  const offset = args.offset;
  return offset !== undefined && offset !== null && offset !== "";
}

function isMarkdownPath(fp: string): boolean {
  return /\.(md|markdown|mdx)$/i.test(fp.trim());
}

function isInsideDir(filePath: string, dir: string): boolean {
  const trimmed = filePath.trim();
  if (!trimmed) return false;
  const rel = relative(resolve(dir), resolve(trimmed));
  return rel === "" || (!rel.startsWith("..") && !isAbsolute(rel));
}

function formatTocOutput(
  fp: string,
  raw: string,
  toc: TocEntry[],
  maxLineBytes: number,
): string {
  const origBytes = byteLen(raw);
  const totalLines = raw.split(/\r?\n/).length;
  const shown = toc.slice(0, MAX_TOC_ENTRIES);
  const lines: string[] = [
    `[output-budget] Markdown TOC for ${fp || "(read)"} (${totalLines}L, ${fmtSize(origBytes)}, ${toc.length} headings)`,
    `Do NOT re-read this file without offset/limit. Call read on ${fp || "(original path)"} with offset=<startLine> and limit=<lines> for only the section(s) you need:`,
    ...shown.map((e) => {
      const indent = e.level >= 3 ? "  " : "";
      const label = clampLine(e.heading, Math.min(120, maxLineBytes));
      return `- L${e.startLine}-L${e.endLine}  ${indent}${label} (${e.lines}L, ${fmtSize(e.bytes)})`;
    }),
  ];
  if (toc.length > shown.length) {
    lines.push(`- ... (${toc.length - shown.length} more headings omitted)`);
  }
  return lines.join("\n");
}

export function clipOutput(
  tool: string,
  args: Record<string, unknown> | null | undefined,
  output: string,
  opts: ClipOptions = {},
): ClipResult {
  const name = (tool || "").toLowerCase();
  const safeArgs = args && typeof args === "object" ? args : {};
  if (!output) {
    return { clipped: false, text: output, mode: "passthrough" };
  }

  const dumpDir = opts.dumpDir ?? DEFAULT_DUMP_DIR;
  const maxLineBytes = opts.maxLineBytes ?? DEFAULT_MAX_LINE_BYTES;
  const origBytes = byteLen(output);
  const totalLines = output.split(/\r?\n/).length;

  if (SHELL_TOOLS.has(name)) {
    const maxBytes = opts.shellMaxBytes ?? DEFAULT_SHELL_MAX_BYTES;
    const maxLines = opts.shellMaxLines ?? DEFAULT_SHELL_MAX_LINES;
    const hasLongLine = output.split(/\r?\n/).some((l) => byteLen(l) > maxLineBytes);
    if (origBytes <= maxBytes && totalLines <= maxLines && !hasLongLine) {
      return { clipped: false, text: output, mode: "passthrough" };
    }
    const dump = saveDump(output, dumpDir, opts.callID);
    const dumpLine = dump.path
      ? `full output saved to ${dump.path} (read with offset/limit or grep)`
      : `dump write failed: ${dump.error}`;
    return {
      clipped: true,
      text: headTailClip(output, maxBytes, maxLines, maxLineBytes, dumpLine),
      dumpPath: dump.path,
      mode: "head_tail",
    };
  }

  if (name === "read") {
    if (hasReadRange(safeArgs)) {
      return { clipped: false, text: output, mode: "passthrough" };
    }
    const fp = getFilePath(safeArgs);
    if (isInsideDir(fp, dumpDir)) {
      return {
        clipped: true,
        text:
          `[output-budget] Refused unbounded read of clipped dump ${fp} (${totalLines}L, ${fmtSize(origBytes)}).\n` +
          `Do NOT read clipped dump files in full; use grep to search or read with explicit offset and limit (e.g. offset=1, limit=80).`,
        mode: "dump_guard",
      };
    }
    const maxBytes = opts.readMaxBytes ?? DEFAULT_READ_MAX_BYTES;
    if (origBytes <= maxBytes) {
      return { clipped: false, text: output, mode: "passthrough" };
    }
    if (isMarkdownPath(fp)) {
      const toc = extractMarkdownToc(output);
      if (toc.length >= 2) {
        return {
          clipped: true,
          text: formatTocOutput(fp, output, toc, maxLineBytes),
          mode: "toc",
        };
      }
    }
    const hintLine = `full file is on disk at ${fp || "(original path)"} (use read with offset/limit or grep)`;
    return {
      clipped: true,
      text: headTailClip(output, maxBytes, DEFAULT_SHELL_MAX_LINES, maxLineBytes, hintLine),
      mode: "head_tail",
    };
  }

  return { clipped: false, text: output, mode: "passthrough" };
}

export default {
  id: "output-budget",

  // ── v2: hook registration ──
  async setup(ctx: any) {
    await ctx.tool.hook("execute.after", (event: any) => {
      const tool = String(event?.tool ?? "");
      const args = (event?.input ?? {}) as Record<string, unknown>;
      const callID = String(event?.id ?? `${event?.sessionID ?? "s"}:${tool}`);
      const content = event?.result?.content;

      if (typeof content === "string") {
        const res = clipOutput(tool, args, content, { callID });
        if (res.clipped) {
          event.result = { ...event.result, content: res.text };
        }
        return;
      }

      if (Array.isArray(content)) {
        const textItems = content.filter(
          (item: any) => item && item.type === "text" && typeof item.text === "string",
        );
        if (textItems.length === 0) return;
        const joined = textItems.map((item: any) => item.text).join("\n");
        const res = clipOutput(tool, args, joined, { callID });
        if (!res.clipped) return;
        const nonText = content.filter((item: any) => !(item && item.type === "text"));
        event.result = {
          ...event.result,
          content: [{ type: "text", text: res.text }, ...nonText],
        };
      }
    });
  },

  // ── v1: hook object ──
  async server() {
    return {
      "tool.execute.after": async (input: any, output: any) => {
        if (typeof output?.output !== "string") return;
        const res = clipOutput(
          String(input?.tool ?? ""),
          (input?.args ?? {}) as Record<string, unknown>,
          output.output,
          { callID: String(input?.callID ?? input?.tool ?? "call") },
        );
        if (res.clipped) {
          output.output = res.text;
        }
      },
    };
  },
};
