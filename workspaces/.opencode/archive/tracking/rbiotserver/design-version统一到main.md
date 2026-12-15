---
type: design
date: 2026-10-11
status: 已完成
repo: rbiotserver
---

# 四仓 Version 统一到 main（rbiotserver 侧）

## 决策

- **背景**：四仓 Version 声明位置三分（本仓 api/version.go init() 赋值 / rblogserver main.go 带 v 前缀 / rbEdgeServer data/version.go），用户拍板统一到 main 入口文件。
- **方案**：main 声明 `var Version = "x.y.z"`（无 v 前缀，单一事实源）+ 启动时注入下游包变量。被否方案：B（HTTP handler 闭包移 main——exhook/日志等非 HTTP 消费方仍需注入，两套机制并存）；C（-ldflags -X 构建注入——版本不进源码，go run 显示 dev，与"源码可见"诉求相悖）。核心约束：Go main 包不可被 import，下游（api/data/exhook）只能靠注入。
- **本仓改动**：`rbiotserver.go`（main）加 `var Version = "2.8.3"` + main() 首行注入 `api.Version`；`api/version.go` 删 init() 赋值（`var Version string`，不赋默认值避免双事实源漂移），getVersionImpl 不动；build.sh 提取源 api/version.go → rbiotserver.go（正则 `^var Version = `，四仓统一）。
- **踩坑**：edit 时曾误删 `var Version string` 声明行导致 undefined 编译错，已当场发现修复——包级 var 与注释需一体迁移。

## 验证

- `go build ./...` + `go vet ./api/` 通过；build.sh sed 提取干跑输出 2.8.3；storage/repository 双后端测试全过（回归）。
