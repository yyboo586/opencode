# 任务：002 移除左侧用户输入索引面板

> 勾选规则：`- [x] N.M` 才会被跟踪；每条完成即勾。

## 1. 文档

- [x] 1.1 `proposal.md` / `design.md` / `tasks.md`
- [x] 1.2 `README.md` §6 标注已移除；API 表删两行；§7 的"索引面板跳转"改为会话序号跳转
- [x] 1.3 `VISION.md` 迭代索引加 002；`MEMORY.md` Tracking 加 002

## 2. 前端

- [x] 2.1 删 `renderIndexPanel` / `idxOpen` / 弹层三函数 / `fullTextCache` / `IDX_KEY`
- [x] 2.2 `renderThreadView` 去掉 `/user-inputs` 请求与面板挂载；三视图去掉 idx 状态类，改 `detail` 类
- [x] 2.3 `renderList` 移除 `detail` 类；`syncIdxState` 删除
- [x] 2.4 `style.css` 删 `--idx-*` / `main.idx-*` / `.idx*`，加 `main.detail { width: 80%; margin: 0 auto; }`

**验收**：thread/step/report 无 `.idx` 节点；详情页宽度 = 视口 × 80%（左右各 10%）；列表页仍 1280 居中；无控制台报错。

## 3. 后端

- [x] 3.1 `store.go` 删 `UserInput` / `UserInputs` / `userInputsV2` / `fillSnippets` / `UserInputText`
- [x] 3.2 `server.go` 删两个路由与 handler，更新 `New` 注释
- [x] 3.3 删 8 个测试；`TestV2_AssistantTimes_UserInputs_Text` 收窄为 `TestV2_AssistantTimes`

**验收**：`go build ./...` 通过；`grep -r "user-inputs\|UserInput" internal static` 为空。

## 4. 整体验收

- [x] 4.1 `go test ./session-viewer/...` 全绿
- [x] 4.2 headless 三视图冒烟：无 JS 报错，thread 无 `.idx`，step/report 正常
- [x] 4.3 `📊 context` / `🧠 memory` 面板点击跳消息仍可用
- [x] 4.4 v1 老会话三视图冒烟
- [x] 4.5 重启 7788，用户浏览器验收
