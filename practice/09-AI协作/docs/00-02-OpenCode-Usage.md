# OpenCode 配置示例


### opencode.json
```json
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "myprovider": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Canopy Wave",
      "options": {
        "baseURL": "https://inference.canopywave.io/v1",
        "headers": {
          "Authorization": "Bearer your_canopywave_key"
        }
      },
      "models": {
        "zai/glm-5.1": {
          "name": "GLM-5.1"
        },
        "moonshotai/kimi-k2.6": {
          "name": "Kimi-K2.6"
        },
"minimax/minimax-m2.5": {
          "name": "MiniMax-M2.5"
        }
      }
    }
  }
}
```

---

## 配置目录结构

OpenCode 遵循 [XDG Base Directory 规范](https://specifications.freedesktop.org/basedir-spec/latest/)，两个目录职责不同：

| 目录 | XDG 变量 | 放什么 | 实际内容 |
|---|---|---|---|
| `~/.config/opencode/` | `XDG_CONFIG_HOME` | 用户可编辑的**配置** | `opencode.jsonc`（全局配置）、`skills/`（用户级 skill）、`agents/`、`plugins/` |
| `~/.local/share/opencode/` | `XDG_DATA_HOME` | 运行时自动生成的**数据** | `auth.json`（登录凭证）、`opencode.db`（会话历史 ~400M）、`snapshot/`（undo 快照）、`log/`、`tool-output/` |

**一句话**：`~/.config` = 你写的，`~/.local/share` = opencode 自己生成的。

📚 来源：
- [OpenCode Config 文档](https://opencode.ai/docs/config/) — `~/.config/opencode/opencode.json` 全局配置
- [OpenCode CLI 文档](https://opencode.ai/docs/cli/) — `auth login` 命令：凭证存储在 `~/.local/share/opencode/auth.json`
- `opencode uninstall --help` — `--keep-config` / `--keep-data` 两个 flag 印证了这个二分
```