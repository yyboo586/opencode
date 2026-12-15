---
title: 右上角转圈排查：会话/分区修复
type: task
topic: mqtt-navbar-spin
status: 已完成
date: 2026-09-24
updated: 2026-11-04
repo: rb-mqtt-server-page
summary: 根因已闭环；前端改动与 power-meter 502 待办
---

# 右上角转圈排查 → 会话/分区修复（2026-09-24）

> 2026-11-04 用户确认已处理，归档；待办不再跟踪。
> 原 note：根因已闭环；待批前端改动与 power-meter 502 独立待办未完成。

## 问题链路（已闭环）

1. 症状：noaudit 页右上角（navBar.lang 左侧）四个点永久旋转
2. 定位：AvatarDropdown.vue:21 `<a-spin>` 占位符，v-if="currentUser.name" 永假
3. 数据链：/user/info 返回 name="" → RightContent.vue:51 1500ms 一次性快照（非响应式）→ 永不恢复
4. 根因（后端代码实证 rbiotserver/user/user_info.go:54-75）：GetUserSession 取不到会话 → 故意返 200+空壳（describe "sdfds 在一f sdf" 即 :51 硬编码）而非 401
5. 触发条件：localStorage Access-Token 还在（前端认为已登录）+ 会话 cookie 失效（7 天过期）→ 卡转圈；清 cookie 重登/隐私模式 = 新会话 → 正常

## 会话形态（curl 实验闭环）

- gorilla CookieStore：rbiot_server_session，HttpOnly，MaxAge 604800（7 天），会话数据编码在 cookie 值内（服务端无状态，重启不丢）
- /user/info 只认会话 cookie，无视 Authorization 头（无凭证/写死JWT/真实token 三种实验响应逐字节一致）
- login 返回 token 为 UUID，仅前端路由守卫用（permission.js:21）；后端不认

## 关键陷阱（推翻过的结论）

- request.js:57 写死 JWT（exp 2045）**不是死代码**：power-meter 路由 PowermeterFormMiddleware（utils/power_middleware.go:17）强制校验 Authorization Bearer JWT（HS256 + utils/jwt.go:9 secretKey）；login 的 UUID token 会被拒。删掉写死 JWT = power-meter 全 401。结论：保持现状不动
- power-meter 401 vs 502 区分：401=中间件拦（无 JWT），502=过鉴权后转发下游不可用（api/power_meter_forward.go mTLS ReverseProxy）

## 分区修复（2026-09-24 执行）

- build.sh 失败根因：test-env opengauss 13 天前初始化，EnsureSchema 仅内联当天+预建 7 天窗口（p_20260911~p_20260917，上界 09-18 00:00）；go test 直连 DB 不启动 rbiotserver 进程 → StartDailyPartitionMaintenance（rbiotserver.go:83）从未对 test 库执行 → 窗口耗尽 P0002
- 修复：3 表（t_mqtt_message/t_log/t_forever_data）× 13 分区（p_20260918~p_20260930），DDL 与 executor/opengauss.go:87 CreatePartitionSQL 逐字一致
- 验证：3 表各 20 分区 max_upper=1790812800000（10-01 00:00）；worker/job、user、api 测试全绿
- 防复发（未做，备选）：worker/job 测试 TestMain 调分区预建自愈 / test-env db.sh up 后固化补分区 SQL

## rbiotserver 401 改动（用户手动改，已 git diff 确认）

- user/user_info.go 无会话分支：200 空壳 → http.Error(w, "会话失效，请重新登录", 401)
- 前端既有链路自动接住：request.js:27 401 拦截 + permission.js:49-58 GetInfo 失败 → Logout → 跳登录页（带 redirect）
- 待办：编译部署 8008 → curl 验证 401 → 浏览器矩阵（登录→删 rbiot_server_session cookie→刷新→应跳登录页不转圈）

## 待批前端改动（本仓库 rb-mqtt-server-page）

- RightContent.vue：1500ms 快照 → computed 响应式
- AvatarDropdown.vue：空 name 显示占位替代永久转圈

## 独立待办

- power-meter 502：转发下游（rb-power-meter-server）服务不可用，需检查该服务
- 可选体验项：Login.vue:162 登录后消费 redirect 参数回原页面
EOF