---
title: 整库打包 WSL 慢，改用 Git Bash（2026-12-04）
type: reference
domain: 工程化
tags: [打包, tar, WSL, Git Bash, 9p, 跨机拷贝]
summary: 42G 整库在 WSL 走 9p 慢；改用 Windows 侧 tar 全量单文件打包，方案已定但未执行
---

# 整库打包 WSL 慢，改用 Git Bash（2026-12-04）

> 结论先行：整库 42G，WSL 里 tar 读写 `/mnt/d` 跨 9p；改在 Windows 侧（Git Bash 或 Windows 原生 tar）打包走原生 NTFS。当前状态：方案与命令已定，**尚未实际执行打包**。

## 需求分析

**目标与验收**

- 目标：把 `D:\platform\Deployment` 整个仓库（42G）打成单文件 tar 拷到另一台电脑；打包在 Windows 侧完成，避免 WSL 的 `/mnt/d` 9p 开销。
- 验收：Git Bash 或 Windows 原生 tar 输出单文件 tar、退出码 0；归档内中文路径正常（`tar -tf ... | head` 可见 `Deployment/边缘服务器/...`）；按 D1 全量包含 `.git`、`local/`、`build/`、两个部署包目录及已有 `.tar.gz`；目标机解包后 `git status --short` 干净；拷贝后 sha256 与源一致（建议）。

## 方案与实施

**最终采用**

- D1 打包范围：全量 42G（2026-12-04 采纳）。包含 `.git`（650M）、`local/`（16G）、`build/`（1.9G）、既有发布包（约 6.8G）。被否：排除 `local/`（约 26G，php 构建目录/镜像备份可否重建未确认）；仅 Git 内容（约 1G，不含镜像/build 不能直接部署）。失效条件：确认 `local/` 可重建且不需要既有发布包时可改排除。
- D2 打包形式：单文件 tar、不压缩（2026-12-04 采纳），用 Git Bash GNU tar 1.35 或 Windows 原生 `C:\Windows\System32\tar.exe`。被否：`-z` gzip（单线程，6.8G 已是 `.tar.gz` 收益低）；WinRAR（慢、Linux 需 unrar）；robocopy 直拷（接收方式未定，单文件更通用）。失效条件：目标机可直连共享/U 盘且不需单文件时 robocopy 更快。

**排查关键事实**

- 仓库在 `/mnt/d/platform/Deployment`（WSL 走 DrvFs/9p）；整库 42G，`local/` 一个目录就 4.3 万文件（`find local -type f | wc -l` = 43042）。
- 本机实测 `.opencode`（121MB、小文件多）：WSL tar 读冷 28.6s / 热 1.6s；Git Bash GNU tar 1.35 读 0.63s；Windows 原生 tar 热读 0.27s；WSL tar 写 121MB 到 `/mnt/d` 8.9s；Windows 原生 tar 写同文件 0.35s。结论：WSL 瓶颈是跨 9p 逐文件 I/O，Windows 侧是原生 NTFS。数字只作相对比较、未严格冷热对齐；Windows 原生 tar 首跑曾 27s 异常（疑 Defender，可临时排除 `D:\platform\Deployment`）；“整库 42G 会快很多”属推断未跑完整对比。
- 兼容性：Git Bash / Windows 原生 tar 归档均 UTF-8 路径（`od` 校验）；仓库跟踪文件无 `100755`、无符号链接（exec=0/symlink=0），Windows 打包不保权限无实际影响，`.sh` 继续 `bash xxx.sh` 调用；最长路径跟踪文件 128、`local/` 199、`.opencode` 96，加前缀仍 <260；`.gitattributes` `* text=auto eol=lf`，tar 按字节复制不改行尾；Git Bash 在 `D:\Program Files\Git`（tar 1.35），`sha256sum`/`timeout` 自带。
- 仓库构成（2026-12-04）：`.git` 650M；`边缘服务器` 12G（1.7.1 7.2G + 已压缩包 4.5G）；`物联网服务器` 12G（1.7.0 4.6G + 1.7.1-CDB 4.8G + 1.7.0.tar.gz 2.3G）；`local` 16G（`php-image-build` 6.2G、`php-image-build-v19981` 4.2G、`archive-php` 2.0G、`php-image-build-edge` 1.2G、`infopublic-3.5.6` 1.1G、镜像备份约 1.3G；含测试凭据文件，跨机拷贝前确认范围）；`build` 1.9G；`.opencode` 121M；`SITE_RECORDS` 130M。
- 环境：D: 剩余 397G；目标盘需 exFAT/NTFS（FAT32 不支持 42G 单文件）。

## 结果与边界

- 方案已定，未执行；未生成 tar。预计耗时 3–10 分钟（SSD）/ 7–15 分钟（HDD）属推断，未实测整库。

**遗留 / 下一步**

1. 打包（Git Bash；U 盘已插则直接写目标盘，少一次 42G 写读）：`cd /d/platform && time timeout 14400 tar -cf /d/Deployment-20261204.tar Deployment`；输出不要放 `Deployment/` 内，`/d/` 换实际盘符，不加 `-z`，盘慢时调大 `timeout`。
2. 抽验中文：`tar -tf /d/Deployment-20261204.tar | head -20`。
3. 校验（建议）：生成 `Deployment-20261204.tar.sha256`，目标机 `sha256sum -c`。
4. 目标机解包：Linux `tar -xf <tar> -C <path>`；Windows+WSL 在 Windows 侧解包，勿往 `/mnt/d` 解 42G。
5. 解包后 `git status --short` 应干净；权限位不需恢复。
6. 备选：目标机可直连共享/U 盘且不需单文件时用 `robocopy D:\platform\Deployment <目标> /E /MT:32`，省掉打包/解包。

## 来源

- 会话：`ses_dbfb3ee3effeGjVckjDowxY8LN`（2026-12-04，“在 git bash 打包大型 Deployment 仓库”）。
- 实测：`du -sh`、`find`、`git ls-files -s`、`tar -cf` 计时、`od` 编码校验（数字见「排查关键事实」）。
- 相关：仓库 `.gitattributes`、`.gitignore`、`AGENTS.md`（Git 追踪规则）。
