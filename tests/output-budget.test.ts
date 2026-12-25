import { afterEach, describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, readFileSync, readdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { clipOutput, extractMarkdownToc } from "../plugins/output-budget";

const createdDirs: string[] = [];

function makeTempDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "output-budget-test-"));
  createdDirs.push(dir);
  return dir;
}

afterEach(() => {
  // No rm per repo rules; leave small /tmp dirs alone or rely on OS cleanup.
  createdDirs.length = 0;
});

function buildLargeMarkdown(withLineNumbers: "none" | "pipe" | "colon"): string {
  const rawLines: string[] = [
    "# 运维台账样例",
    "",
    "## 基本信息",
    ...Array.from({ length: 20 }, (_, i) => `| 字段${i} | ${"基本信息内容".repeat(25)} |`),
    "",
    "## 待办事项（下次现场）",
    "```bash",
    "# 这不是标题，代码块里的注释应忽略",
    "## 也不是标题",
    "echo ok",
    "```",
    ...Array.from({ length: 25 }, (_, i) => `- 待办 ${i}: ${"长文本说明".repeat(28)}`),
    "",
    "### 子项 A",
    ...Array.from({ length: 15 }, (_, i) => `子项内容 ${i} ${"细节".repeat(40)}`),
    "",
    "## 检查状态",
    ...Array.from({ length: 20 }, (_, i) => `| 项${i} | 通过 | ${"检查证据".repeat(25)} |`),
  ];

  if (withLineNumbers === "pipe") {
    return rawLines.map((line, idx) => `${String(idx + 1).padStart(5, "0")}| ${line}`).join("\n");
  }
  if (withLineNumbers === "colon") {
    return rawLines.map((line, idx) => `${idx + 1}: ${line}`).join("\n");
  }
  return rawLines.join("\n");
}

describe("extractMarkdownToc", () => {
  test("extracts headings and ignores fenced code block comments (raw + numbered)", () => {
    for (const mode of ["none", "pipe", "colon"] as const) {
      const md = buildLargeMarkdown(mode);
      const toc = extractMarkdownToc(md);
      const headings = toc.map((t) => t.heading);

      expect(headings).toContain("## 基本信息");
      expect(headings).toContain("## 待办事项（下次现场）");
      expect(headings).toContain("### 子项 A");
      expect(headings).toContain("## 检查状态");
      expect(headings.some((h) => h.includes("这不是标题") || h.includes("也不是标题"))).toBe(false);

      const first = toc.find((t) => t.heading === "## 基本信息");
      expect(first).toBeDefined();
      expect(first!.startLine).toBe(3);
      expect(first!.endLine).toBeGreaterThan(first!.startLine);
      expect(first!.bytes).toBeGreaterThan(0);
    }
  });
});

describe("clipOutput", () => {
  test("passes through small bash/shell/grep/read outputs without creating dump files", () => {
    const dumpDir = makeTempDir();
    for (const tool of ["bash", "shell", "grep", "read"]) {
      const out = "line 1\nline 2\nline 3\n";
      const res = clipOutput(tool, { filePath: "/tmp/a.md" }, out, { dumpDir, callID: "c1" });
      expect(res.clipped).toBe(false);
      expect(res.text).toBe(out);
      expect(res.dumpPath).toBeUndefined();
    }
    expect(readdirSync(dumpDir)).toEqual([]);
  });

  test("clips large bash/shell/grep output (>12KB or >200 lines) with lossless dump", () => {
    const dumpDir = makeTempDir();
    const lines = Array.from({ length: 260 }, (_, i) => `row-${i + 1}: payload data ${"x".repeat(40)}`);
    const raw = lines.join("\n");
    const res = clipOutput("bash", { command: "grep foo bar" }, raw, { dumpDir, callID: "call/123" });

    expect(res.clipped).toBe(true);
    expect(res.dumpPath).toBeDefined();
    expect(existsSync(res.dumpPath!)).toBe(true);
    expect(readFileSync(res.dumpPath!, "utf8")).toBe(raw);
    expect(res.text).toContain("[output-budget]");
    expect(res.text).toContain(res.dumpPath!);
    expect(res.text).toContain("row-1:");
    expect(res.text).toContain("row-260:");
    expect(Buffer.byteLength(res.text, "utf8")).toBeLessThan(Buffer.byteLength(raw, "utf8"));
  });

  test("clamps minified long lines (>2000 bytes per line) safely on UTF-8", () => {
    const dumpDir = makeTempDir();
    const chineseChunk = "中".repeat(2200); // 6600 bytes per line
    const raw = Array.from({ length: 10 }, (_, i) => `L${i}:${chineseChunk}`).join("\n");
    const res = clipOutput("shell", { command: "cat bundle.js" }, raw, { dumpDir, callID: "min1" });

    expect(res.clipped).toBe(true);
    expect(res.dumpPath).toBeDefined();
    expect(readFileSync(res.dumpPath!, "utf8")).toBe(raw);
    // Ensure no replacement character from broken UTF-8 slicing
    expect(res.text.includes("\uFFFD")).toBe(false);
    // First line should be clamped well below 6600 bytes
    const firstOutputLine = res.text.split("\n")[0];
    expect(Buffer.byteLength(firstOutputLine, "utf8")).toBeLessThanOrEqual(2100);
    expect(Buffer.byteLength(res.text, "utf8")).toBeLessThan(12500);
  });

  test("exempts read calls with explicit offset, but clips limit-only >16KB .md read", () => {
    const dumpDir = makeTempDir();
    const raw = buildLargeMarkdown("pipe");
    expect(Buffer.byteLength(raw, "utf8")).toBeGreaterThan(16000);

    const resOffset = clipOutput(
      "read",
      { filePath: "/mnt/d/a.md", offset: 10 },
      raw,
      { dumpDir, callID: "r1" },
    );
    expect(resOffset.clipped).toBe(false);
    expect(resOffset.mode).toBe("passthrough");
    expect(resOffset.text).toBe(raw);

    const resOffsetLimit = clipOutput(
      "read",
      { filePath: "/mnt/d/a.md", offset: 1, limit: 150 },
      raw,
      { dumpDir, callID: "r1b" },
    );
    expect(resOffsetLimit.clipped).toBe(false);
    expect(resOffsetLimit.mode).toBe("passthrough");
    expect(resOffsetLimit.text).toBe(raw);

    // limit without offset acts like an unbounded read from line 1 and must trigger TOC.
    const resLimitOnly = clipOutput(
      "read",
      { filePath: "/mnt/d/a.md", limit: 150 },
      raw,
      { dumpDir, callID: "r2" },
    );
    expect(resLimitOnly.clipped).toBe(true);
    expect(resLimitOnly.mode).toBe("toc");
    expect(resLimitOnly.dumpPath).toBeUndefined();
    expect(resLimitOnly.text).toContain("[output-budget]");
    expect(resLimitOnly.text).toContain("/mnt/d/a.md");
    expect(readdirSync(dumpDir)).toEqual([]);
  });

  test("returns compact Markdown TOC for unbounded >16KB .md read with >=2 headings without creating dump files", () => {
    const dumpDir = makeTempDir();
    for (const mode of ["none", "pipe", "colon"] as const) {
      const raw = buildLargeMarkdown(mode);
      const fp = "/mnt/d/platform/Deployment/SITE_RECORDS/SITE_INFOS/demo.md";
      const res = clipOutput(
        "read",
        { filePath: fp },
        raw,
        { dumpDir, callID: `md-${mode}` },
      );
      expect(res.clipped).toBe(true);
      expect(res.mode).toBe("toc");
      expect(res.dumpPath).toBeUndefined();
      expect(res.text).toContain("[output-budget]");
      expect(res.text).toContain(fp);
      expect(res.text).toContain("offset");
      expect(res.text).toContain("limit");
      expect(res.text).not.toContain(dumpDir);
      expect(res.text).not.toContain("full output saved to");
      expect(res.text).toContain("## 基本信息");
      expect(res.text).toContain("## 待办事项（下次现场）");
      expect(res.text).toContain("## 检查状态");
      expect(res.text).not.toContain("也不是标题");
      expect(res.text).toMatch(/L\d+-L\d+/);
      expect(Buffer.byteLength(res.text, "utf8")).toBeLessThan(4000);
    }
    expect(readdirSync(dumpDir)).toEqual([]);
  });

  test("falls back to head+tail clip for unbounded >16KB non-md or heading-poor md without creating dump files", () => {
    const dumpDir = makeTempDir();
    const rawLog = Array.from({ length: 300 }, (_, i) => `log-${i + 1} ${"data".repeat(20)}`).join("\n");
    const resLog = clipOutput(
      "read",
      { filePath: "/tmp/huge.log" },
      rawLog,
      { dumpDir, callID: "log1" },
    );
    expect(resLog.clipped).toBe(true);
    expect(resLog.mode).toBe("head_tail");
    expect(resLog.dumpPath).toBeUndefined();
    expect(resLog.text).toContain("log-1 ");
    expect(resLog.text).toContain("log-300 ");
    expect(resLog.text).toContain("/tmp/huge.log");
    expect(resLog.text).toContain("offset/limit");
    expect(resLog.text).not.toContain(dumpDir);
    expect(resLog.text).not.toContain("full output saved to");

    const flatMd = Array.from({ length: 250 }, (_, i) => `paragraph ${i + 1} ${"内容".repeat(20)}`).join("\n");
    const resMd = clipOutput(
      "read",
      { filePath: "/tmp/flat.md" },
      flatMd,
      { dumpDir, callID: "flat1" },
    );
    expect(resMd.clipped).toBe(true);
    expect(resMd.mode).toBe("head_tail");
    expect(resMd.dumpPath).toBeUndefined();
    expect(resMd.text).toContain("paragraph 1 ");
    expect(resMd.text).toContain("paragraph 250 ");
    expect(resMd.text).toContain("/tmp/flat.md");
    expect(resMd.text).toContain("offset/limit");
    expect(resMd.text).not.toContain(dumpDir);
    expect(resMd.text).not.toContain("full output saved to");
    expect(readdirSync(dumpDir)).toEqual([]);
  });

  test("blocks unbounded read of clipped dump files without creating a second dump", () => {
    const dumpDir = makeTempDir();
    // ~14KB (>12KB shell threshold, <16KB read threshold)
    const raw14k = Array.from({ length: 180 }, (_, i) => `line-${i + 1}: ${"a".repeat(70)}`).join("\n");
    expect(Buffer.byteLength(raw14k, "utf8")).toBeGreaterThan(12_000);
    expect(Buffer.byteLength(raw14k, "utf8")).toBeLessThan(16_000);
    const dump14k = clipOutput("bash", { command: "cmd14" }, raw14k, { dumpDir, callID: "d14" });
    expect(dump14k.dumpPath).toBeDefined();

    // ~25KB (>16KB read threshold)
    const raw25k = Array.from({ length: 320 }, (_, i) => `line-${i + 1}: ${"b".repeat(70)}`).join("\n");
    expect(Buffer.byteLength(raw25k, "utf8")).toBeGreaterThan(16_000);
    const dump25k = clipOutput("bash", { command: "cmd25" }, raw25k, { dumpDir, callID: "d25" });
    expect(dump25k.dumpPath).toBeDefined();

    const beforeCount = readdirSync(dumpDir).length;
    expect(beforeCount).toBe(2);

    const checks: Array<{ args: Record<string, unknown>; raw: string }> = [
      { args: { filePath: dump14k.dumpPath! }, raw: raw14k },
      { args: { path: dump14k.dumpPath! }, raw: raw14k },
      { args: { filePath: dump25k.dumpPath! }, raw: raw25k },
      { args: { path: dump25k.dumpPath! }, raw: raw25k },
      { args: { path: dump25k.dumpPath!, limit: 80 }, raw: raw25k },
    ];
    for (const c of checks) {
      const res = clipOutput("read", c.args, c.raw, { dumpDir, callID: "r-dump" });
      expect(res.clipped).toBe(true);
      expect(res.mode).toBe("dump_guard");
      expect(res.dumpPath).toBeUndefined();
      expect(Buffer.byteLength(res.text, "utf8")).toBeLessThan(400);
      expect(res.text).toContain("[output-budget]");
      expect(res.text).toContain("offset");
      expect(res.text).toContain("limit");
      expect(res.text).toContain("grep");
    }
    expect(readdirSync(dumpDir).length).toBe(beforeCount);

    // Explicit offset+limit on dump file is allowed.
    const slice = raw25k.split("\n").slice(0, 50).join("\n");
    const allowed = clipOutput(
      "read",
      { path: dump25k.dumpPath!, offset: 1, limit: 50 },
      slice,
      { dumpDir, callID: "r-dump-range" },
    );
    expect(allowed.clipped).toBe(false);
    expect(allowed.mode).toBe("passthrough");
    expect(allowed.text).toBe(slice);

    // Sibling dir with similar prefix must not be treated as inside dumpDir.
    const siblingPath = `${dumpDir}-other/a.txt`;
    const smallSibling = "hello sibling\n";
    const siblingRes = clipOutput(
      "read",
      { path: siblingPath },
      smallSibling,
      { dumpDir, callID: "r-sibling" },
    );
    expect(siblingRes.clipped).toBe(false);
    expect(siblingRes.mode).toBe("passthrough");
    expect(siblingRes.text).toBe(smallSibling);
  });

  test("leaves non-target tools untouched", () => {
    const dumpDir = makeTempDir();
    const big = "x".repeat(30000);
    for (const tool of ["edit", "write", "todowrite", "question", "task", "skill"]) {
      const res = clipOutput(tool, {}, big, { dumpDir, callID: `nt-${tool}` });
      expect(res.clipped).toBe(false);
      expect(res.text).toBe(big);
    }
    expect(readdirSync(dumpDir)).toEqual([]);
  });
});
