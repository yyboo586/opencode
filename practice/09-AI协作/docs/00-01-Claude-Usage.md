
> **迁移说明（2026-07-01）**：本仓库已从 Claude Code 迁移至 opencode，当前 AI 工具配置见 [00-02-OpenCode-Usage.md](00-02-OpenCode-Usage.md) 与根目录 `opencode.json`。本文保留为历史归档，内容不再维护。

# Claude CLI 配置指南

---

## 一、安装与代理配置

- Windows WSL 使用，需要启用 Clash Allow LAN，并将代理写入 `$HOME/.bashrc` 文件。

```bash
# 安装依赖
sudo apt update && sudo apt install nodejs npm

# 切换到美国节点
curl -fsSL https://claude.ai/install.sh | bash
claude --version
```

代理配置（写入 `$HOME/.bashrc`）：

```bash
export http_proxy=http://192.168.0.202:7890
export https_proxy=http://192.168.0.202:7890
export no_proxy=localhost,127.0.0.1,::1
```

---

## 二、配置文件

### 2.1 settings.json（API 配置）

#### 硅基流动
```json
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "sk-你的硅基流动密钥",
    "ANTHROPIC_BASE_URL": "https://api.siliconflow.cn",
    "ANTHROPIC_MODEL": "Pro/MiniMaxAI/MiniMax-M2.5",                  // 默认使用的模型。
    "ANTHROPIC_SMALL_FAST_MODEL": "deepseek-ai/DeepSeek-V4-Flash",    // 极轻量、要求低延迟的小任务，如单行注释、变量重命名建议
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "deepseek-ai/DeepSeek-V4-Pro",   // 简单的代码补全、轻量问答、快速信息提取
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "Pro/zai-org/GLM-5.1",          // 常规编码、理解与提问、中等难度的Bug修复、代码解释
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "Pro/moonshotai/Kimi-K2.6",       // 极其复杂的架构设计、跨文件重构、大规模代码生成、长程Agent任务
    "API_TIMEOUT_MS": "3000000",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"                   // 不反馈数据
  },
  "enabledPlugins": {
    "gopls-lsp@claude-plugins-official": true
  },
  "skipDangerousModePermissionPrompt": true
}
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "sk-你的硅基流动密钥",
    "ANTHROPIC_BASE_URL": "https://api.siliconflow.cn",
    "ANTHROPIC_MODEL": "Pro/MiniMaxAI/MiniMax-M2.5",
    "ANTHROPIC_SMALL_FAST_MODEL": "deepseek-ai/DeepSeek-V4-Flash",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "deepseek-ai/DeepSeek-V4-Pro",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "Pro/zai-org/GLM-5.1",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "Pro/moonshotai/Kimi-K2.6",
    "API_TIMEOUT_MS": "3000000",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"
  },
  "enabledPlugins": {
    "gopls-lsp@claude-plugins-official": true
  },
  "skipDangerousModePermissionPrompt": true
}
```

#### DeepSeek
```json
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "sk-xxxx",
    "ANTHROPIC_BASE_URL": "https://api.deepseek.com/anthropic",
    "ANTHROPIC_MODEL": "deepseek-v4-pro[1m]",
    "ANTHROPIC_SMALL_FAST_MODEL": "deepseek-v4-pro[1m]",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "deepseek-v4-pro[1m]",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "deepseek-v4-pro[1m]",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "deepseek-v4-pro[1m]",    
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"
  },
  "enabledPlugins": {
    "gopls-lsp@claude-plugins-official": true
  },
  "skipDangerousModePermissionPrompt": true
}
```

#### MiniMax
```json
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "sk-cp-KLp-xxxx-Sg0cdm101oGRgnhIJxluS-WS660Bk",
    "ANTHROPIC_BASE_URL": "https://api.minimaxi.com/anthropic",
    "ANTHROPIC_MODEL": "minimax M3",
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"
  },
  "enabledPlugins": {
    "gopls-lsp@claude-plugins-official": true
  },
  "skipDangerousModePermissionPrompt": true
}
```

#### GLM
```json
{
  "env": {
    "ANTHROPIC_AUTH_TOKEN": "xxx.HGeVUfkIWaQytykK",
    "ANTHROPIC_BASE_URL": "https://open.bigmodel.cn/api/anthropic",
    "ANTHROPIC_MODEL": "GLM-5.2[1m]",
    "ANTHROPIC_SMALL_FAST_MODEL": "GLM-5.2[1m]",
    "ANTHROPIC_DEFAULT_HAIKU_MODEL": "GLM-5.2[1m]",
    "ANTHROPIC_DEFAULT_SONNET_MODEL": "GLM-5.2[1m]",
    "ANTHROPIC_DEFAULT_OPUS_MODEL": "deepseek-v4-pro[1m]",     
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"
  },
  "enabledPlugins": {
    "gopls-lsp@claude-plugins-official": true
  },
  "skipDangerousModePermissionPrompt": true
}
```


### 2.2 .claude.json（登录状态）

```json
{
  "hasCompletedOnboarding": true
}
```

### 2.3 settings.local.json（项目权限）

```json
{
  "permissions": {
    "defaultMode": "bypassPermissions"
  }
}
```

或：

```json
{
  "permissions": {
    "defaultMode": "acceptEdits"
  }
}
```

---

## 三、常用命令

| 命令 | 作用 |
|------|------|
| `/resume` | 继续上次会话 |
| `/context` | 查看上下文状态 |
| `/compact` | 压缩对话历史 |
| `/clear` | 清空对话 |