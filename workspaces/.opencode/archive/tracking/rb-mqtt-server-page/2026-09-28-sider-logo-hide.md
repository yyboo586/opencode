---
type: design
date: 2026-09-28
status: 已完成
repo: rb-mqtt-server-page
---

# 侧栏顶部 logo 隐藏

## 决策（2026-09-28）

- **采纳**：`src/layouts/BasicLayout.vue` 的 `menuHeaderRender` 插槽中，logo `<img>` 加 `v-show="false"` 隐藏；代码保留，恢复时删掉该属性即可。收起态头部留白（`h1` 自带 `v-show="!collapsed"`，无需额外改动）。
- **被否**：
  - 彻底删除 `<img>`——收起态（80px）头部按原设计只显示 logo，删除后全空且无法快速恢复；
  - 换其他图标（如 assets/logo2.svg）——用户确认是"移除/隐藏"需求，非替换。

## 现状

- 展开态：侧栏顶部只显示标题文字「绿色低碳物联平台系统(网络版)软件V2.1」。
- 收起态：头部留白。
- **已发布 1.18.1**（2026-09-28）：master 合并点 50b1042 + 锚点 f18ad6f + annotated tag `1.18.1`；CHANGELOG/package.json 已对齐；未 push（等用户手动推）。本仓库 tag 序列（1.2.x）与显示版本序列（1.18.x）双口径，本次起 tag 跟随显示版本（用户拍板 1.18.1）；1.18.0 无 tag（锚点 7c39a65），序列存在空洞。

## 部署踩坑（2026-09-28）

- 生产构建 externals 掉 vue/vue-router/vuex/axios（vue.config.js assetsCDN），dist/index.html 引用**本站路径** `/vue/*.min.js` 四件套。
- 这四件**不在构建产物里**，是历史上手工放进服务器 `public/vue/` 的——整目录替换 public 会把它丢掉，报 `Uncaught ReferenceError: Vue is not defined`。
- 修复：从容器内 `public_old_0928/vue/` 拷回 `public/vue/` 即可，无需重启。
- **结论：更新前端不能只 cp dist，必须保留服务器 public/ 下的非构建产物（vue/ 四件套等）。**
- 已验证（2026-09-28，解镜像层确认）：`rbiotserver_2.5.5.img` 镜像内自带 `usr/local/rbiotserver/public/{index.html,vue/四件套}` —— 全新安装不缺文件；线上容器 public/ 是长期 docker cp 热更新态，与镜像脱节，整目录替换才会踩坑。另：镜像烙的是旧页面（含 logo），删容器重建不 cp 新页面会回退老版本。
