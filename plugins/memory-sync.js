// memory-sync — 记忆协同自动触发插件（全局，双兼容 v1/v2）
//
// 机制定位（全局 memory-mechanism.md v2）：
//   主机制 = 会话开始注入规则（每轮 system）；
//   兜底   = compaction 前提醒落检查点。
//
// 刻意不再"每次 edit/write 后提醒"：那会诱导操作流水式写作。
// 写入时机由机制规定（拍板/根因/验证/状态变化/会话末），插件只保证规则在场。
//
// 兼容形态（官方 Support V1）：
//   - v2 读 default.id + setup(ctx)；
//   - v1（>=1.18.29）读 default.server(input, options)。
// 两套 hook 各自实现，共享注入文本。

import { existsSync } from "node:fs";
import { join } from "node:path";

// 每轮注入的常驻规则（v1: experimental.chat.system.transform；v2: ctx.session.hook("context")）
const SYSTEM_RULE = `[记忆协同] 本项目使用 .opencode/ 跨会话记忆（MEMORY.md 索引 + memory/ + tracking/ + archive/）。
规则：tracking/ 只放进行中/受阻；终态必须移入 archive/tracking/ 并同步索引。只在拍板/根因/验证/状态变化/会话末写文档，不写操作流水。新建前先查重 topic，同一 topic 只留 1 篇进行中。详见全局 memory-mechanism.md。`;

// compaction 前提醒：确保未完成任务有可续接的检查点
const COMPACT_REMINDER = `\n\n【记忆检查点】上下文即将压缩：按 memory-mechanism v2 落一次检查点（当前状态 / 下一步 / 未验证项）。终态任务移入 archive/tracking/，索引同步更新。`;

function isEnabled(directory) {
    return existsSync(join(directory, ".opencode"));
}

export default {
    id: "memory-sync",

    // ── v2：hook 注册式 ──
    async setup(ctx) {
        const enabled = isEnabled(ctx.location.directory);

        await ctx.session.hook("context", (event) => {
            if (!enabled) return;
            if (!event.system.some((part) => part?.text?.includes("记忆协同"))) {
                event.system.push({ type: "text", text: SYSTEM_RULE });
            }
        });

        await ctx.session.hook("compaction", (event) => {
            if (!enabled) return;
            if (Array.isArray(event?.context)) {
                event.context.push(COMPACT_REMINDER);
            } else if (Array.isArray(event?.system)) {
                event.system.push({ type: "text", text: COMPACT_REMINDER });
            }
        });
    },

    // ── v1：返回 hook 对象式 ──
    async server({ directory }) {
        const enabled = isEnabled(directory);

        return {
            "experimental.chat.system.transform": async (_input, output) => {
                if (!enabled) return;
                if (!output.system.some((s) => s.includes("记忆协同"))) {
                    output.system.push(SYSTEM_RULE);
                }
            },
            "experimental.session.compacting": async (_input, output) => {
                if (!enabled) return;
                if (Array.isArray(output?.context)) {
                    output.context.push(COMPACT_REMINDER);
                }
            },
        };
    },
};
