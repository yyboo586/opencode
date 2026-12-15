---
title: platform-conn 迁移批（2026-11-03）
type: task
topic: platform-conn-migration
status: 已完成
date: 2026-11-03
updated: 2026-11-03
repo: rbedgeserver
summary: 已提交 e335b83（v1.5.5）
template: task-v1
---

# platform-conn 迁移批

## 目标

DB 连接参数上收 Nacos 共享配置；库名/schema 固化为服务身份；search_path 收紧单 schema；删除 integration-test 目录。追溯型 change 已建并归档，代码与 specs 已入库。

## 决策台账

- 配置/身份分离：库名 `rb_edge`、schema `edge` 为常量（`data/service_identity.go`），非配置项（2026-11-02 拍板）
- search_path 单 schema（无 public 兜底）：2026-10-24 事故修复方向，缺表 fail-fast
- `DatabaseConfig` 去 DSN 化（删 `Dsn` 字段）：编译期强制调用方迁移，DSN 拼装下沉 rbstorage.Open
- integration-test 退役：license 资产迁仓根 `tools/`+`configs/`（git rename），备份 `/tmp/opencode/integration-test-removed-20261102`

## 排查路径

- 双审 P1 证伪过程：`net/url` 的 `Username()` 对 nil 接收者 nil-safe（返回空串），真实问题是静默匿名连接而非 panic → TDD Red 用例固化后改为显式报错
- 配置迁移残留：全仓 grep `.Dsn` / `GetConfigData().Database` / `database:` 零命中
- 并发/资源：启动链失败路径均显式 `exec.Close()`，无连接泄漏

## 结果

- **已提交 `e335b83`**（v1.5.5，54 文件 +1289/−2003）：代码批 + 归档 change + 主 specs 同步
- change `2026-11-03-platform-conn-nacos-migration` 已归档，specs 已同步主 specs（platform-conn 新建 / storage MODIFIED+REMOVED / logging、build-engineering ADDED）
- 双审 P1/P2 全修；`go build ./...` ✓、`go vet` 仅存量警告、config/storage 关键测试 ✓、脚本语法 ✓

## 遗留 / 下一步

- rbstorage 伪版本 `20261102062651` 待上游打 tag 后对齐（已登记 deploy-prep）
- 生产部署前置：Nacos 预发布 `cipher-aes-platform-base.yaml`、openGauss `rb_app` 账号预建（见 memory/deploy-prep.md）
