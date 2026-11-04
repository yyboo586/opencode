// memory-sync — 记忆协同自动触发插件（全局，双兼容 v1/v2）
//
// 机制定位（全局 memory skill v3，2026-11-03 起写入授权制，2026-11-04 引入 task/note 孵化模型）：
//   主机制 = 会话开始注入规则（每轮 system），强调"没要求就不写"；
//   兜底   = compaction 前提醒"询问是否记录"，不自动写。
//
// 刻意不再"每次 edit/write 后提醒"：那会诱导操作流水式写作。
// 插件只保证规则在场，不触发任何写入。
//
// 兼容形态（官方 Support V1）：
//   - v2 读 default.id + setup(ctx)；
//   - v1（>=1.18.29）读 default.server(input, options)。
// 两套 hook 各自实现，共享注入文本。

import { existsSync } from "node:fs";
import { join } from "node:path";

// 每轮注入的常驻规则（v1: experimental.chat.system.transform；v2: ctx.session.hook("context")）
const SYSTEM_RULE = `[记忆协同] 已迁服务仓的项目 .opencode/ 只保留 MEMORY.md + TOPICS.md + memory/；tracking/ 放任务与探索中的主题笔记（note），memory/ 放成熟主题（knowledge/howto）；终态任务/笔记移工作区 .opencode/archive/tracking/<repo>/（Practice 待迁）。
规则：默认不新建、不修改记忆文档——用户没要求就不写；确需落盘先问一句（写什么/放哪/为什么），同意才写。新建前先查 TOPICS.md 与 topic 查重；主题笔记有结论就离开 note（决定做→task；决定不做/暂不做→knowledge），用户确认后才移入 memory。细则加载 memory skill。`;

// compaction 前提醒：只提示询问，不自动落盘
const COMPACT_REMINDER = `\n\n【记忆检查点】上下文即将压缩：如有未落盘的关键结论，先询问用户是否记录，不要自动写。`;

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
