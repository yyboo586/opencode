# workbench — 个人工作台

一个进程、一个端口，收拢每天要用的两个页面：

| 页面 | 路径 | 数据源 |
|---|---|---|
| 日报看板 | `/board/` | PostgreSQL（建议云端实例） |
| 会话浏览 | `/sessions/` | 本机 `~/.local/share/opencode/opencode.db`（SQLite） |

只绑 `127.0.0.1`，不提供远程部署；登录一次，两个页面共用会话。

## 快速开始

```bash
cd workbench
docker compose -f docker-compose.dev.yml up -d   # 可选：本地 PG，测试/离线用
WORKBENCH_PASS=dev go run .                      # http://127.0.0.1:7799
```

首次启动自动执行 `internal/board/store/migrations/` 下的迁移并建表（版本记在 `schema_migration`）。

## 参数

| flag | 环境变量 | 默认值 | 说明 |
|---|---|---|---|
| `-addr` | `WORKBENCH_ADDR` | `127.0.0.1:7799` | 监听地址（只绑本机） |
| `-pass` | `WORKBENCH_PASS` | 无（必填） | 全局登录口令，缺失直接启动失败 |
| `-dsn` | `WORKBENCH_DSN` | `postgres://daily:daily@127.0.0.1:55432/daily?sslmode=disable` | 看板 PG，生产换云端连接串 |
| `-db` | `WORKBENCH_DB` | `~/.local/share/opencode/opencode.db` | opencode SQLite |
| `-log` | `WORKBENCH_LOG` | `~/.local/share/opencode/log` | opencode 日志目录（传文件则取父目录） |

云库不可达时进程照常启动：`/board/api/*` 返回 503 并说明原因，`/sessions/` 不受影响。
会话库不存在则直接失败——那是本机固定路径，缺了说明环境不对。

## 模块边界

```
internal/webui/      全局登录（单口令 + cookie）、ETag 静态托管
internal/board/      日报看板：clock / store(PG) / web / testdb
internal/sessions/   会话浏览：store(SQLite) / web / logfile / memory / testdb
cmd/memory-lint/     记忆索引校验 CLI（二进制名和参数保持不变）
static/              index.html（入口）/ login.html / board/ / sessions/
```

两个子应用的接口都挂在自己的前缀下，内部仍用各自的 `/api/...` 路径：

```
/                    工作台入口页
/login               登录页
/api/auth/*          登录 / 登出 / 会话检查
/api/health          健康检查（免登录）
/board/api/*         看板：tasks / subtasks / report
/sessions/api/*      会话：meta / sessions / llm-logs
```

## 测试

```bash
docker compose -f docker-compose.dev.yml up -d
go test ./...
```

看板用例需要真实 PostgreSQL：每个用例建独立 schema，结束 `drop schema cascade`，不碰 `public`。
连不上库是**失败**而不是跳过。指向其他实例用 `WORKBENCH_TEST_DSN`。

只跑会话侧（不需要 PG）：`go test ./internal/sessions/... ./internal/webui/...`

## 构建

```bash
go build -o bin/workbench .
go build -o bin/memory-lint ./cmd/memory-lint
```

产物统一放 `bin/`（已被 `.gitignore` 忽略）。

## 设计文档

- 产品总纲：`docs/VISION.md`
- 看板：`docs/board/VISION.md` + `docs/board/design.md`（交互与数据模型的真相源）
- 会话：`docs/sessions/VISION.md` + `docs/sessions/README.md`（需求档案）+ `docs/sessions/iterations/`

## 已知限制

- 进程重启后旧 cookie 全部失效（会话密钥启动时随机生成），需要重新登录一次。
- 只支持本机访问；没有多用户、没有远程部署开关。
- 看板依赖云库；库不可达时看板只读不到数据，会话浏览正常。
- 会话浏览依赖本机 opencode 数据库与日志目录。
- 会话主界面“近7天”首次查询要解析约 100MB assistant JSON（冷启动 0.4~1.1s，热态约 0.2s）；“今日/全部”约 50ms。当前不做缓存，刷新即查询。
