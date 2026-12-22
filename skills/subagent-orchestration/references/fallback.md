# 监控兜底细则与反例

> 主 Agent 处理子 Agent 状态/异常/超时前必读；本文件是兜底细则与反例的唯一真相源。预算阈值见 `SKILL.md` §5；handoff/轮换见 `references/handoff.md`；模型池见 `references/models.md`。
> 平台命令对应：OpenCode `session.py summary <sessionID>`；`agy` `agy_session.py summary <conversationId>`。`agy` 备用模型按 agy 适配版模型枚举与规则；review 两路拿不到不同模型时用任意两个不同可用模型，都不可用则停下问用户。

## 1. 监控与兜底细则

- 启动前预检模型；启动后记录 sessionID。
- 后台结果为主：主 Agent 在等待期间继续自己的非重叠工作（范围界定、画像、P0/P1 复现、现场判断、下一段命令）；**不 sleep、不轮询**。
- 收到结果：
  - `done` → 交调用方业务裁决/校验；
  - `context-checkpoint` → 按 `references/handoff.md` 起新 session 接续；任务继续，不标 abandoned；
  - `model-unavailable` / 子 Agent 立即失败 → 同 slot 换 `references/models.md` 的备用模型重派；review 两路都拿不到不同模型 → 用任意两个不同可用模型；都不可用 → 停止并问用户；
  - `blocked` → 按子 Agent 报告的缺证据/矛盾处理，不自行猜。
- 超时（约 10 分钟无结果）：只查一次 `session.py summary <sessionID>` 看最后一步/ctx；卡住 → 标 `abandoned`，起新 session（同模型 + handoff）继续；不循环等待。
- review 双审长跑等待期：≥10 分钟主动查一次 `session.py summary <sid>`；ctx 接近/超过 300K 软线即要求收口/handoff，不等用户提醒。
- 校验时机：主 Agent 只在子 Agent 返回后做 diff/一致性校验，不在写的过程中校验。

## 2. 反例

- 两个 reviewer 用同一模型 / 同一 provider 同家族（盲区相关）。
- 弹框只问一次却在每次 follow-up 重问；或换模型时不告知。
- 子 Agent 到 300K 还开新文件、到 400K 不交接；或超过 500K 还在跑。
- 把 `context-checkpoint` 当任务失败；或拿摘要代替源文件指针；或一个 session 硬扛 600K。
- doc-write / explore 模型窗口 <1000K 仍按 1000K 阈值派单。
- 主 Agent sleep/轮询；或子 Agent 没返回就一直等，不做自己的复核。
- 写文档子 Agent 超过 1 个并发写共享台账。
- 省略 `model` 继承主 Agent 模型。
- 子 Agent 读另一侧报告，破坏盲审。
