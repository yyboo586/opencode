
> **迁移说明（2026-07-01）**：本文机制描述基于 opencode，已将宿主名称替换为 opencode。opencode 的 MCP 生命周期机制类似（宿主进程管理子进程、按需调用、退出时终止），但具体实现细节可能略有差异。配置位置见根目录 `opencode.json` 的 `mcp` 字段。

# MCP Server 生命周期与工具发现机制

> MCP 服务器由 opencode 自动管理生命周期，启动时一次性发现所有工具。

---

## 一、MCP Server 生命周期

### 启动流程

MCP 服务器由 opencode **自动管理生命周期**：

```
opencode 启动 → 读取 mcp.json → 记下要启动的程序路径
                                         ↓
首次调用工具时 → fork/exec 启动子进程 → 通过 stdin/stdout 用 JSON 对话
                                         ↓
opencode 退出 → SIGTERM 子进程 → 自动终止
```

### 关键要点

| 特性 | 说明 |
|------|------|
| 启动时机 | 首次调用对应工具时自动拉起，不是启动 opencode 时 |
| 运行形态 | 子进程关系（stdio transport），不是后台守护进程 |
| 退出处理 | opencode 退出时自动结束，无需额外清理 |
| 服务类型 | 不是 systemd/Windows 服务，只活在 opencode 进程生命周期内 |

---

## 二、多 MCP Server 配置与工具发现

### 可以配多个

`mcp.json` 可以写多个 server：

```json
{
  "mcpServers": {
    "safe-sql-analyzer": { ... },
    "redis-helper": { ... },
    "file-search": { ... }
  }
}
```

### 启动时一次性全部查完，不是触发 Skill 才查

流程：

```
opencode 启动
  │
  ├─ 读取 mcp.json，发现 3 个 server
  ├─ 启动 3 个子进程
  ├─ 向每个子进程发送 tools/list（你们有哪些工具？）
  ├─ 收集所有工具的签名和描述
  │
  └─ 把所有工具信息塞进系统提示词
     └→ 模型每轮对话都看到全部工具，不需要挨个问
```

### 关键结论

| 问题 | 答案 |
|------|------|
| 可以配多个 MCP 服务器吗？ | ✅ 可以 |
| 大模型要挨个问"你有什么工具"吗？ | ❌ 不需要——框架自动完成 |
| 触发 Skill 才去问对应服务器吗？ | ❌ 不是——启动时就一次性查完 |
| 模型知道工具来自哪个服务器吗？ | ❌ 不知道——看到的是合并后的工具列表 |

---

## 三、Skill 不控制工具的"可见性"

Skill 不决定哪些工具"出现"或"隐藏"，而是给模型一份"使用说明书"：

```
没 Skill 时：模型知道有 execute_readonly_query 这个工具，但不知道怎么用
触发 Skill 后：模型收到规则 —— "只能用 SELECT，必须加 LIMIT 100"
```

---

## 四、数量多了的问题

| 问题 | 说明 |
|------|------|
| 工具列表太长 | 每轮对话都占用上下文窗口 |
| 选择难度增加 | 模型选择正确工具的难度增加 |

**实践建议：**

- 不宜配太多 MCP 服务器
- 控制每个 server 暴露的工具数量

---

## 五、配置位置

MCP 服务器配置在 `opencode.json` 中：

```json
{
  "mcpServers": {
    "safe-sql-analyzer": {
      "command": "node",
      "args": ["path/to/server.js"]
    }
  }
}
```

---

*来源：Q-A 2026-05-13*