---
type: debug
date: 2026-10-10
status: 已完成
repo: rbiotserver
---

# docker 镜像构建 arm64 基座陷阱：amd64 镜像被静默用 arm64 base 模拟构建

## 现象

build.sh 构建 2.8.3 镜像时 `RUN yum install`（[2/7]）卡慢：AppStream 元数据 16MB @ 98 kB/s，185s+ 仍在下载，看似挂死/超时。

## 根因链（本机实测坐实）

1. Dockerfile 无 digest pin（tag `anolisos:8.8`），构建机 BuildKit 元数据缓存仍把 tag 解析到旧 digest `sha256:4311f8a…`；registry 已重发 tag（现 list digest `sha256:b5aceb02…`，arm64=39fa61d5 / amd64=694dbff9），旧 digest 现为 404。
2. 本机镜像库中 `4311f8a…` 绑定的是 **arm64** 变体（上一次 arm64 构建遗留绑定）。
3. `docker build --platform linux/amd64` 因此拿 arm64 base 继续（仅 `WARN: InvalidBaseImagePlatform`），所有 RUN 走 QEMU 模拟 → 下载被压到 ~100 kB/s（实测：宿主直连 mirror 8.7 MB/s，容器内模拟 arm64 curl 115 kB/s，与 yum 98 kB/s 吻合）。
4. 本机 binfmt 已注册 qemu-aarch64（build.sh 为 arm64 阶段注册），错误路径不报警、静默出正确"形状"的错误产物。

## 影响

- `rbiotserver:v2.8.3_amd64`（2026-10-10 10:13 产出）：元数据 amd64、实际 rootfs 为 arm64（容器内 `uname -m`=aarch64；/bin/sh、coreutils 均 arm64），靠本机 qemu 才能跑；**真 amd64 生产机（无 binfmt）启动即 exec format error**。`bin/rbiotserver_v2.8.3_amd64.tar` 同源污染，未验证前禁发部署机。
- `rbiotserver:v2.8.3_arm64`：正常（arm64 rootfs + arm64 二进制，/bin/sh 与 rbiotserver ELF e_machine=b7 00）。
- Go 二进制本身正确（交叉编译无误），仅镜像层/导出 tar 受影响。

## 验证记录（关键命令与结果）

- 同 build.sh 命令（无 --pull）：`FROM` 解析旧 digest 4311f8a → WARN 平台不匹配 → RUN uname = aarch64。
- 同 Dockerfile 加 `--pull`：`FROM` 重解析新 digest b5aceb02 → 取 amd64 变体 → RUN uname = x86_64（原生速度）。
- `docker run --rm --platform linux/amd64 rbiotserver:v2.8.3_amd64 sh -c 'uname -m'` → aarch64（坐实坏镜像）。
- v2.8.1_amd64 历史镜像同法自检 = x86_64（正常），说明该陷阱为近期出现（registry 重发 tag + 本机绑定漂移后触发）。

## 修复方案（待拍板）

- 推荐：build.sh `docker build` 加 `--pull`（强制每次重解析 tag）；重建 amd64 镜像 + 重导 tar，校验容器内 uname=x86_64。
- 备选：一次性 `docker builder prune` 清陈旧元数据（会丢全部构建缓存，代价大）；或 build-arg 按架构分别 pin digest（可复现性最强，改动大）。
- 兄弟仓库 rbEdgeServer / rbIotDataserver 同 Dockerfile/build.sh 模式同风险，是否同步待拍板。

## 备注

- 环境暗雷：Docker Desktop 代理 `192.168.0.118:7890` 当前不可达（宿主 env 代理 122:7890 可达）；daemon 拉 registry 新内容时 No Proxy 不含 aliyuncs 鉴权域，可能报 proxyconnect 失败（本次修复路径因内容已在本地缓存未触发）。
- build.sh 本身无任何超时；"超时"来自调用方（终端/工具）。
- 测试残留镜像 basecheck:amd64 / bc3:nopull / bc3:pull 待清理。

## 闭环（2026-10-12）

- **拍板口径**：不走全量 `--pull`（每次构建都重拉基础镜像），改为 build.sh `ensure_base_image`——每段 `docker build` 前校验本地 `anolisos:8.8` 平台（`docker image inspect .Architecture`），与目标架构不符才显式 `docker pull --platform linux/$ARCH` 定向重拉；双向架构都覆盖，网络代价最小。
- **四仓同步**：rbEdgeServer / rbiotserver / rblogserver / rbIotDataserver build.sh 全部加固（四仓同构补丁：BASE_IMAGE 常量 + ensure_base_image 函数 + docker build 前调用）。
- **rbEdge v1.5.4 实测通过**：amd64/arm64 两镜像 `inspect .Architecture` 各自正确，双 tar 导出齐。
- **根因补全**（相对本文首版分析）：除 BuildKit 元数据缓存旧 digest 外，同 tag 单平台的经典 image store 会让「上一架构构建 pull 的 base」覆盖本地 tag，`--platform` 也只告警不重拉——两机制叠加。
- **遗留**：① v2.8.3_amd64 坏镜像 + bin/rbiotserver_v2.8.3_amd64.tar 仍在本地，下次 build.sh 会重建覆盖（未重建前禁发部署机依旧有效）；② rbiotserver build.sh 本次加固与 tsl/visualdevice 远端化等改动未提交；③ 测试残留镜像清理仍待办。

## 追加：.dockerignore allowlist 漏 !public/（2026-10-12）

- **现象**：`./build.sh` 于 `COPY public/` 步骤失败：`failed to compute cache key: "/public": not found`。
- **根因**：10-11 板测 8008 管理台 404 的修复（Dockerfile 补 `COPY public/`）未同步 `.dockerignore`——该文件是 allowlist 形态（`*` 全排除 + 白名单放行），漏 `!public/` 导致前端产物根本进不了 build context（context 26MB = 二进制+cert）。工作区 `public/` 实际存在且完整（= dist_release_1.19.0 + vue/ 四件套，与前端仓 tag 1.19.0 同源，diff 核验）。
- **修复**（与审核 W「public/ 干净克隆构建断」同源收口）：① `.dockerignore` 补 `!public/` + 头注；② build.sh docker build 前校验 `public/index.html`，缺失报错并给更新指引；③ AGENTS.md 新增「public/ 目录」章节（为什么/怎么更新/四处联动：.gitignore /public/ ↔ .dockerignore !public/ ↔ Dockerfile COPY ↔ build.sh 校验）。
- **状态**：代码改动完成（.dockerignore / build.sh / AGENTS.md，未提交）；build.sh 完整双架构验证由用户手动执行中。
- **关联**：Deployment runbook §五「rbiotserver 镜像重建 2.8.3」仓内前置条件就绪；入部署包（1.7.0-成都银行 arm images/，替换旧无 public 的 rbiotserver_2.8.4.img）由用户在 Deployment 侧安排。
