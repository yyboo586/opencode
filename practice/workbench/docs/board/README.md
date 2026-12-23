# 日报看板 — workbench 模块

三列看板（待办 / 进行中 / 已完成）＋ 一键生成工作日报。挂在工作台的 `/board/` 下，和会话浏览共用一次登录。

- **设计真相源**：`docs/board/design.md`。改代码前先读它，拍板过的交互不要擅自改。
- **目标与非目标**：`docs/board/VISION.md`。

## 快速开始

```bash
cd workbench
docker compose -f docker-compose.dev.yml up -d   # 本地 PG（127.0.0.1:55432，测试/离线用）
WORKBENCH_PASS=dev go run .                      # 打开 http://127.0.0.1:7799/board/
```

首次启动自动执行 `internal/board/store/migrations/` 下的迁移并建表（版本记在 `schema_migration`）。

## 参数（属于整个工作台）

| flag | 环境变量 | 默认值 | 说明 |
|---|---|---|---|
| `-dsn` | `WORKBENCH_DSN` | `postgres://daily:daily@127.0.0.1:55432/daily?sslmode=disable` | 看板 PG；日常用云端实例，测试用本地 compose |
| `-addr` | `WORKBENCH_ADDR` | `127.0.0.1:7799` | 工作台监听地址 |
| `-pass` | `WORKBENCH_PASS` | 无（必填） | 工作台全局登录口令 |

云库不可达时工作台仍会启动：看板接口返回 503 并带原因，会话浏览照常可用；
数据库恢复后重启 workbench 即可。

## 测试

```bash
docker compose -f docker-compose.dev.yml up -d
go test ./internal/board/...
```

测试需要真实 PostgreSQL：每个用例子建独立 schema，结束 `drop schema cascade`，不碰 `public`。
连不上库是**失败**而不是跳过（跳过的测试对它覆盖的行为没有任何保证）。
指向其他实例用 `WORKBENCH_TEST_DSN`。

## 构建

```bash
go build -o bin/workbench .
```

产物统一放 `bin/`（已被 `.gitignore` 忽略）。

## 本机常驻（systemd 示例）

```ini
[Unit]
Description=personal workbench
After=network-online.target

[Service]
WorkingDirectory=/opt/workbench
Environment=WORKBENCH_DSN=postgres://user:pass@cloud-host:5432/daily?sslmode=disable
Environment=WORKBENCH_PASS=换成你的口令
ExecStart=/opt/workbench/workbench -addr 127.0.0.1:7799
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

注意三点：

- 进程重启后旧 cookie 全部失效（会话密钥是启动时随机生成的），需要重新登录一次。
- 静态资源由 `internal/webui/static.go` 托管，带 `ETag` + `Cache-Control: no-cache`。
  这么做是必须的：`embed.FS` 的修改时间是零值，`http.FileServer` 不会发任何缓存头，
  部署新版后浏览器会继续用旧 JS（实测导致请求带上已删除的字段）。
- 走明文 HTTP 时浏览器禁用 `navigator.clipboard`，「复制」按钮会自动退回 `execCommand`，功能不受影响。

## 目录结构

```
workbench/
├── internal/board/clock/          # 唯一时间源：UTC 毫秒 ↔ 上海日历日
├── internal/board/store/          # 看板全部 SQL
│   ├── store.go                   # 父任务 + 子项 + 日报
│   ├── migrate.go                 # 版本化迁移执行器
│   └── migrations/                # 001_init.sql / 002_subtask.sql / 003_drop_project.sql / 004_recurring.sql
├── internal/board/web/            # 看板 JSON API（tasks / subtasks / report）
├── internal/board/testdb/         # 测试用隔离 schema
├── static/board/                  # index.html / app.js / style.css（无构建步骤）
└── docs/board/                    # VISION.md + design.md + 本文件
```

## 数据库迁移

启动时自动执行 `internal/board/store/migrations/` 下未应用的脚本，版本记在 `schema_migration` 表。
新增结构变更时加一个 `00N_xxx.sql`，**必须写成幂等**（`add column if not exists`、
`drop constraint if exists` 再加），因为老库第一次接上迁移机制时会重跑 001。
