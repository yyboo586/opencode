---
title: 大模型应用开发学习路径
type: note
topic: llm-learning-path
date: 2026-11-05
updated: 2026-11-09
repo: practice
summary: L3 实装完成；从零重写第 1 关通过，待修 3 项
template: note-v1
---

# 大模型应用开发学习路径

## 时间线

### 2026-11-05 — 路线选定与 Probe 定位

#### 起点

从会话中的真实问题进入：shell 变量引用 → curl 401（单引号不展开）→ `stream:true` 一次响应收到多条 `data:`。由“SSE 要不要深挖”引出“大模型该怎么学”的路线选择。

已解决的前置盲区（下次不必重讲）：

- 单引号内 `$VAR` 不展开，curl header 必须用双引号。
- `stream:true` 是**一个 HTTP 响应** + `Transfer-Encoding: chunked` + SSE 事件流，不是多次响应；同一 `id`/`created`/`request_id` 可验证。
- SSE 事件以空行分隔，`data: [DONE]` 是哨兵；`delta` 需客户端拼接，`finish_reason=stop` 表示结束；`usage` 流式默认缺失。

#### 路线选择

三条候选：A 应用开发（API 契约 → 上下文工程 → 工具调用 → RAG → 评估）、B 原理（tokenizer → transformer → 训练 → 推理引擎）、C AI 协作工程。**选定 A**，理由：可验证、与现有 Go 后端栈衔接、能解释已观察到的现象。B 留到有真实疑问后再进。

练习载体：**先 curl（配 jq/python3 -m json.tool），S5 之后再转 Go**，避免语言细节干扰协议层观察。

#### Probe 结果（2026-11-05）

六道分级题，自评即为判定依据：

| 题 | 领域 | 自评 | 判定 |
|---|---|---|---|
| Q1 | messages 结构与历史拼接 | 推得出“放完整历史”，但无编码实践 | 名词层（推理对、无证据） |
| Q2 | token 与上下文窗口 | C（知道计费，不知换算） | 名词层 |
| Q3 | 流式消费 | C（刚知道 `[DONE]`；usage 缺失/代理缓冲/重连均不理解） | 名词层偏规则层 |
| Q4 | 采样参数 | D | 真空 |
| Q5 | 工具调用 | D | 真空 |
| Q6 | 评估方法 | C（有对比直觉，无方法） | 名词层 |

判定：**六个分支全部停在“听过/能推”一层，机制层与实操层为空**。Q1 是典型样本——能推出正确方案但没有可复现证据，按“推理层正确 ≠ 规则层可验证”处理，不算掌握。

#### 知识依赖图

```mermaid
flowchart TD
  S1["S1 一次非流式调用"] --> S2["S2 messages 与历史拼接"]
  S1 --> S4["S4 采样参数"]
  S2 --> S3["S3 token 与窗口"]
  S3 --> S5["S5 流式消费"]
  S4 --> S5
  S5 --> L2["L2 上下文工程"]
  L2 --> L3["L3 工具调用 / Agent 循环"]
```

#### L1 五步计划

| 步 | 核心问题 | 产物 | 验收 |
|---|---|---|---|
| S1 | 请求必填字段？响应字段谁生成？ | 一次非流式调用的完整 JSON 存盘 | 说清 `usage` 三项含义与 `finish_reason` 来源 |
| S2 | 模型“记得”上文，为何说它无状态？ | 两轮对话，第二轮只发新消息看是否失忆 | 解释“记忆 = 每次重发历史” |
| S3 | 一个中文字几个 token？超长报错什么样？ | 用 `usage` 反推中文 token 数 | 能估算并做截断 |
| S4 | `temperature` / `top_p` 改了什么？ | 同 prompt 不同 temperature 跑 5 次 | 说出 `finish_reason` 各取值触发条件 |
| S5 | `delta` 怎么拼成完整回答？ | 拼完整文本 + 打印 usage | 处理 `reasoning_content` 分流与 `[DONE]` |

每步固定节奏：讲一个推理步骤 → 自己跑 → 回贴结果 → 变条件题；答不上退回上一步。

#### 中断点：S1 已布置、三道题未答

```bash
curl -s https://api.minimax.cn/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"model":"MiniMax-M3.1-Flash","messages":[{"role":"user","content":"用一句话解释什么是 token"}],"max_completion_tokens":200}' \
  -o /tmp/llm-resp.json

jq . /tmp/llm-resp.json
```

待答：

1. `id`、`created`、`model` 三项里，哪项是请求里带的、哪两项是服务端生成的？
2. `usage` 三个数字分别数什么？为什么 `completion_tokens` 不等于肉眼字数？
3. `max_completion_tokens` 改成 `16` 后 `finish_reason` 变成什么？说明服务端做了什么？

#### 续接方式（跨环境）

新会话开场说明：**“继续 Practice 的大模型学习，读 `.opencode/tracking/llm-learning-path.md`，从 2026-11-07 条的中断点（S5 流式消费或 L2 上下文工程）开始，按 20-03 §0 执行。”** 课件与规则以 `09-AI协作/docs/20-03-ai-learning-method.md` 为准（§0 两条硬约束：文档 ≠ 掌握、严格老师角色）。

### 2026-11-06 — S1、S2 闭环；turn3 冲突消解待验证

#### S1（usage 账本）— 通过

- 响应字段归属：`id` / `created` 服务端生成，`model` 回显请求。
- 两次调用对比（messages 仅差 content 尾部的「(在大模型语义)」）：
  - `max_completion_tokens=200`：prompt 212 / cached 197 / completion 109（reasoning 76 + content 33）。
  - `max_completion_tokens=16`：prompt 207 / cached 128 / completion 16（全部 reasoning，`content` 为空）/ `finish_reason=length`。
- 结论：`prompt_tokens` 是序列化后的整段输入（服务商模板 + role 标记 + content），不是消息字数；`completion_tokens` 含 reasoning；`max_completion_tokens` 只是上限；`total = prompt + completion` 是定义而非发现。
- 待验证：`cached_tokens` 197→128 的差异无法用前缀长度解释，需厂商文档或受控实验。
- 学习者纠正：缓存是**前缀缓存**（自己此前发过同前缀），非跨用户共享；命中只影响计费，不影响 prompt 计数。

#### S2（无状态）— 通过

- turn1 回复「记住了」；turn2a（带历史）答 `yyboo`，prompt 229；turn2b（无历史）答「我还不知道你的名字。你愿意告诉我吗？」，prompt 205；差 24 ≈ 两条历史消息 + role 标记。
- 结论：服务端不保存会话；「记忆」= 客户端每次重发历史。三层区分（参数记忆 / 上下文 / KV 缓存）见文末笔记。

#### turn3 异常：伪造 assistant 历史未被采信

- 输入：user「记住：我的名字叫 yyboo。」→ assistant「你叫张三。」→ user「我叫什么？」
- 实测：「你叫 **yyboo**。刚才回答错了，抱歉。」
- 解释：模型读到了 assistant 历史（自称“刚才回答错了”），但冲突时优先采信 user 陈述。修正此前“只会在伪造前提上回答”的断言——实际是对整个 messages 联合条件生成 + 训练偏好加权，是倾向不是规则。
- 未区分假设：H1 忽略 assistant 历史 / H2 采纳但与 user 冲突时让位 / H3 温度噪声。单次观测不足以定因果。

#### 中断点（2026-11-07 已闭环，见下条）

- **T2 对照实验**：user「你好」→ assistant「你叫张三。」→ user「我叫什么？」，`temperature:0` 连跑 3 次，观察是否稳定答「张三」。
- 目的：排除 H3（稳定性），区分 H1/H2（是否使用 assistant 历史）。
- T2 结果出来后：进 S3（token 估算与截断），或先补讲冲突消解。

### 2026-11-07 — T2、温度确定性、reasoning_effort、L3 工具调用

#### T2 结果：H2 成立

- 输入：user「你好」→ assistant「你叫张三。」→ user「我叫什么？」，`temperature:0` 连跑 3 次。
- 三次均答「你叫张三。」→ H1（忽略 assistant 历史）排除；H2（采纳历史，冲突时让位 user）成立；H3 温度噪声被弱证据否定。
- 结论：无冲突时直接采纳 assistant 内容；有冲突时（2026-11-06 turn3）让位给 user 陈述。权重是倾向，不是规则。

#### temperature=0 不保证复现（已实证）

- 同一请求（“随机说一个 1–100 的整数”）跑 20 次：42×13、47×5、50×1、37×1；全部 `finish_reason=stop`，无截断。
- 结论：T=0 是贪心解码（argmax），但工程上不保证同输入同输出——浮点归约顺序、批处理组成、MoE 路由、近并列 logits 任一都能翻转结果。
- 方法论教训：首次实验用 `max_completion_tokens=20`，思考吃满导致 `content=null`，10 次全废。**比较结果前先验证 `finish_reason`，确认测量工具没坏。**

#### reasoning_effort 是软预算

| 档位 | reasoning_tokens（3 次） |
|---|---|
| low | 0 / 5 / 6 |
| medium | 10 / 11 / 16 |
| max | 22 / 39 / 37 |

- 档位间无重叠（low ≤6 < medium 10–16 < max 22–39），档内方差大（max 22–39），样本各 3 次。
- `max_completion_tokens` 是硬闸门，限制 reasoning + content 总量；设小会先砍正文，导致 `content` 空 + `finish_reason=length`。
- 控制思考长度用 `reasoning_effort`；成本敏感场景按档位选，简单任务用 low。

#### L3 工具调用（流程闭环，掌握未验证）

- 请求侧：`tools` 用 JSON Schema 声明；模型返回 `finish_reason=tool_calls`，函数名在 `function.name`，`arguments` 是 **JSON 字符串**（如 `"{\"city\":\"北京\"}"`），不是对象。
- 回传侧：必须带 assistant 的 `tool_calls` + 每个调用一条 `role=tool`（含 `tool_call_id`）。
- 破坏实验结果（均 400，错误码 2013）：
  - 删除 assistant 的 `tool_calls` → `tool result's tool id(...) not found`；
  - 改错 `tool_call_id` → 同上；
  - 声明的调用只回一部分 → `tool call and result not match`。
- 并行调用：一次返回 2 个 `tool_calls`、2 个独立 id；按 id 配对，答案未串城市。
- 模型不校验工具结果：伪造「暴雪 -30℃」被照用，仅加一句语言层面的“数据可能有误”。
- 工程规则：① 参数必须校验（非法 JSON/类型/必填）；② 执行失败也要回一条内容为错误描述的 `tool` 消息，不能跳过；③ 工具循环设最大步数。

#### 进度与中断点

- L1：S1 ✅ / S2 ✅ / S3 ⏭️（用户判定当前无用，跳过，留待真实报错时补）/ S4 ✅ / S5 ⬜
- L2 上下文工程 ⬜；L3 流程 ✅ / **掌握未验证**（2026-11-07 自评仍模糊，见下条）
- 下一步：先做 L3 提取练习（手写消息序列 / 两轮工具循环 / 排错），通过后再选 **S5 流式消费** 或 **L2 上下文工程**。

### 2026-11-07 — 自评：L3 仍模糊，转提取练习

#### 学习者自评

- 对 L3 “仍然感到模糊”：只知道“携带历史消息要遵循某种格式”，尤其工具调用的消息序列仍陌生。
- 判断：这属于**再认 ≠ 掌握**。前面是跟着给定命令跑通，缺的是不看材料、自己重建结构的提取练习（对应 20-03 §0-1：自评不算证据、“跑通”不算掌握）。

#### 已给的心智模型（下次从这里起重讲）

- **工具调用 = 一次 RPC**：`tools` 是服务注册；`assistant.tool_calls` 是发起调用；`tool_calls[].id` 是请求 ID；`role: "tool"` 是响应；`tool_call_id` 是响应关联。
- **三条不变量**：
  1. 配对：每个 `tool_calls[].id` 有且只有一条同 id 的 `tool` 消息；
  2. 顺序：`tool` 消息在声明它的 assistant 之后、下一条 assistant 之前；
  3. 完整：N 个调用必须 N 个结果，多一个少一个都 400（实测 2013）。
- 细节（`type: "function"`、`name`、`arguments` 是 JSON 字符串）允许查文档，不要求背。

#### 中断点（下次直接从这里开始）

1. **手写题**：合上所有命令，凭记忆写出“用户问北京天气 → 调用 get_weather”的完整 4 条 `messages`，字段名写全，并说明每条存在的理由。
2. **迁移题**：两轮工具循环（查天气 → 发短信），写出完整消息序列。
3. **排错题**：给 3 个坏请求，指出违反哪条不变量。
4. 三题都过，L3 才记为“掌握验证通过”；未过则回退重讲。

### 2026-11-09 — L3 实装（REPL/日志）+ 从零重写第 1 关

#### L3 实装（`09-AI协作/examples/llm-toolcall`）

- 默认 REPL，`-once` 保留单次演示；system 消息；`/help` `/clear` `/exit`；非 TTY 自动隐藏提示符；失败的轮次回滚历史；每轮打印 token 用量。
- 顺序不变量实测：`messages=4` 但顺序为 user→tool→tool→assistant 时仍 400/2013；把 assistant 挪到 tool 之前才通过。
- 工具错误文案改可行动版本（「暂不支持成都，当前仅支持北京、上海」）后，`finish_reason` 从 `tool_calls` 变为 `stop`，模型直接转告用户。结论：**工具返回值是给模型的输入，措辞决定行为**。
- 结构化日志：默认 JSON Lines（可 jq）；`LLM_DEBUG=1` 人读格式、body 多行不转义；token 脱敏（header 不记录，body 字面替换为 `***`）。`AppLogger` 拆到 `logger.go`，类型在 `interfaces.go`（用户自行拆分）。

#### 从零重写（`09-AI协作/examples/llm-from-scratch`）

- 起因：自评“理解比上次深，但不能从零写出程序” → 不做新内容，改为不看现成代码的三段式重写。
- 第 1 关（单轮非流式）跑通：打印回答与 usage。
- 踩坑记录：
  - `GET` 请求 → 404（路径/方法不对）；
  - body 正确但缺 `Content-Type: application/json` → 400 `binding: expr_path=messages, missing required parameter`。结论：服务端按 Content-Type 选解析器，裸 JSON 字节不等于 JSON 请求。
- 代码评审待修 3 项：
  1. `Content` 为 `nil` 时解引用会 panic（P0）；
  2. `defer Body.Close()` 放在 `ReadAll` 之后，且 `log.Fatal` 不执行 defer（P1）；
  3. `http.DefaultClient` 无超时（P1）。
- 自测作答：必填字段 `model` + `messages` ✅；`nil` vs 空串语义 ✅；ReadAll/Close 顺序 ⚠️（已纠正：Close 是释放资源不是清空缓冲，Close 后 body 不可读，必须读干再关）。

#### 中断点

1. 修完上述 3 项 → 第 2 关（stdin 多轮；验收：第二句能答出第一句给的名字，且 `prompt_tokens` 增长）。
2. 之后第 3 关（单工具调用）、第 4 关（错误处理）。
3. 全程不看 `09-AI协作/examples/llm-toolcall`；卡住只要提示卡，不要实现。

#### 能力判定

- 读懂 / 修改 / 用日志定位问题：✅（顺序错误、错误文案效果均独立验证）。
- 从零构建：❌ 尚未验证；第 1 关已能独立写出，但循环设计与工具链路仍未独立完成。
- L3 状态：流程与实装 ✅，掌握验证转入 from-scratch 三关。

## 笔记

- 大模型**以输入为条件生成**，他没有事实校验能力，他只会接着最可能的词往下写。

### 服务端不保存会话状态 != 没有缓存

- 记忆分为三层
  - 参数记忆
    - 模型权重
    - 训练完就固定
  - 上下文
    - 输入的message
    - 请求结束就消失
  - 缓存
    - 服务端KV结果
    - 按TTL，可能几分钟~几小时
- 无状态指的是第二层

### role: assistant是什么

- 它是模型自己上一轮的输出，被客户端原样放回上下文。
- 作用
  - 多轮对话: 服务端无状态，模型不知道自己刚才说过什么。把它的历史回复以 assistant 身份放回去，它才知道“我上一句说了 X”
  - few-shot 示范: 给几条 user -> assitant 示例，模型会模仿示例的格式个风格，比纯文字描述更有效
  - 工具调用: assitant 消息里带 tool_calls，下一轮才能把 tool 结果和请求对上

### http ReadAll 必须在 Close 之前执行的原因

- Close的职责是释放资源，不是把数据交给你。
- resp.Body是流，底层连着TCP连接。数据在读取前还在内核/网络缓冲区，不在Go的变量里。