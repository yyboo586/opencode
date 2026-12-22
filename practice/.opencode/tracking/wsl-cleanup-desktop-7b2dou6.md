---
title: DESKTOP-7B2DOU6 C 盘清理实录（2026-12-04）
type: note
topic: wsl-disk-cleanup-desktop-7b2dou6
date: 2026-12-04
updated: 2026-12-16
repo: Practice
summary: 本机 Win11 21H2 / WSL 3.0.5 的 C 盘回收全记录：Docker 清理、稀疏 vhdx 失败（#42179）、回退 compact，空闲 33.3G→69.5G
template: fact-todo-v1
tags: [WSL, 磁盘清理, vhdx, sparse, compact, 实录]
---

# DESKTOP-7B2DOU6 C 盘清理实录（2026-12-04）

> 本文是**本机环境**的完整实录；通用手册见 [C 盘空间清理与 WSL 磁盘运维](wsl-c-drive-cleanup.md)。
> 结论：本机稀疏 vhdx 不可用（上游 bug #42179），最终用「非稀疏 + `wsl --manage --compact`」回收。

## 事实

### 结论

| 指标 | 开始 | 结束 | 变化 |
|---|---|---|---|
| C 盘空闲 | 33.3G | **69.5G** | +36.2G |
| C 盘已用 | 200G（86%） | 163.5G（70%） | -36.5G |
| vhdx 逻辑大小 | 81.6G | **51.3G** | -30.3G |
| vhdx 物理占用 | 81.6G | **51.3G** | -30.3G |
| WSL 内部占用 | 64G | 47G | -17G |
| 稀疏标志 | 未稀疏 | **非稀疏** | 已回退 |

### 系统环境（2026-12-04 实测）

#### 硬件

| 项 | 值 |
|---|---|
| 主机名 | DESKTOP-7B2DOU6 |
| 厂商 / 型号 | ASUS / System Product Name（台式组装机） |
| CPU | Intel Core i7-10700 @ 2.90GHz，8C/16T |
| 内存 | 31.9 GB |
| C 盘 | KINGSTON SNVS250G，233GB SSD（系统盘） |
| D 盘 | ST2000DM005-2CW102，1863GB 机械盘（数据盘） |
| 可移动磁盘 | HIKSEMI USB Device，59GB |

#### 系统与 WSL

| 项 | 值 |
|---|---|
| Windows | Windows 11 专业版 21H2，build 22000.2538 |
| WSL | 3.0.5.0（本次由 2.7.3.0 升级） |
| 内核 | 6.18.58.1-microsoft-standard-WSL2 |
| 发行版 | Ubuntu 24.04.4 LTS，systemd=true，默认用户 yyboo，仅此一个发行版 |
| 磁盘驱动 | vhdmp.sys 10.0.22000.1（2023-10-28） |
| vhdx 路径 | `C:\WSL\Ubuntu\ext4.vhdx`（Lxss BasePath=`C:\WSL\Ubuntu`） |
| Docker | 29.5.3（WSL 内原生 docker，非 Docker Desktop） |
| .wslconfig | `memory=12GB` / `swap=8GB` / `processors=8` / `guiApplications=false` |

#### 磁盘现状（结束时）

| 卷 | 容量 | 空闲 |
|---|---|---|
| C: | 233GB | 69.5GB |
| D: | 977GB | 396.3GB |

### 本次历程（时间线）

#### 16:41 起点

- C 盘：233G 已用 200G，空闲 33G（86%）。
- vhdx：81.6G（87,639,982,080 字节），未稀疏。
- WSL 内部：64G（`/dev/sdd` 1007G）。
- Docker：镜像 37 个 37.23G、容器 13 个、build cache 13.62G、卷 3.35G。

#### 16:45–16:55 Docker 清理 + Windows Temp

| 命令 | 回收 | 说明 |
|---|---|---|
| `docker container prune -f` | 1.81G | 容器 13→4，留下的全是运行中（gjyw-mock / redis / txsql / workbench-pg） |
| `docker image prune -f` | 234M | 7 个悬空镜像 |
| `docker builder prune -f` | 12.09G | build cache 13.62G→1.53G |
| `docker buildx prune --all -f` | — | 无 buildkit 容器，跳过 |

- 未动：有 tag 的镜像（33 个 25.25G，含 opengauss/txsql/nacos 等测试镜像）、命名卷。
- Windows 用户 Temp：6.5G → 0.5G。
- WSL 内部占用：64G → 47G（vhdx 物理未变，仍 81.6G）。

#### 17:02 第一次稀疏转换（失败）

```powershell
wsl --shutdown
wsl --manage Ubuntu --set-sparse true
```

- 转换完成，`fsutil sparse queryflag` 显示已稀疏。
- 但物理占用只从 81.6G → 79.5G，几乎没回收 —— 当时 WSL 2.7.3 的稀疏功能实际被禁用（见「根因」）。

#### 17:0x 网络故障与 WSL 升级

- WSL 启动报错：`CreateInstance/CreateVm/ConfigureNetworking/HNS/0x803b0017`，回退 `networkingMode None`。
- 处理：升级 WSL 2.7.3.0 → **3.0.5.0**；`net stop hns` / `net start hns` / `netsh winsock reset` / `netsh int ip reset`；重启电脑。
- 结果：网络恢复（baidu / github 均 200），容器与 Docker 正常。

#### 17:1x `fstrim`（仍不回收）

```bash
sudo fstrim -v /
# /：957.7 GiB (1028354744320 字节) 已修剪
```

- 物理占用 79.5G → 77.1G，仅回收 2.4G。
- `fsutil sparse queryrange` 汇总已分配范围 = 77.1G，确认空洞仍占宿主簇。
- 命中上游 bug #42179：TRIM 跨未映射块时被 `vhdmp.sys` 丢弃，且后续 TRIM 不恢复。

#### 17:20 回退 compact（成功）

```powershell
wsl --shutdown
wsl --manage Ubuntu --set-sparse false
wsl --manage Ubuntu --compact
```

- vhdx：77.1G → **51.3G**（55,097,425,920 字节），逻辑大小 = 物理占用。
- C 盘空闲：43.6G → **69.4~69.5G**。
- `fsutil sparse queryflag` → `This file is NOT set as sparse`。

#### 17:25 服务恢复

```bash
docker start txsql redis gjyw-mock
```

- 4 个容器 Up；`workbench-pg` 是 `unless-stopped`，随 docker 自启。

### 根因与关键事实

1. WSL 稀疏 VHD 在 **2.5.6 ~ 3.0.1 被禁用**（数据损坏 bug），**3.0.2** 才以实验性恢复（PR #41726）。本机第一次 `--set-sparse true` 在 2.7.3 上执行，标志写上了但功能没生效。
2. **#42179**（2026-11-05 提交，Open）：稀疏 VHDX 上 guest TRIM 跨未映射块时被 `vhdmp.sys` 的 `Vhd2iContinueFileTrim` 丢弃；块在 BAT 里变成 UNMAPPED，但宿主簇不释放，后续 fstrim 也不会回收。
3. `vhdmp.sys` 属于 Windows，升级 WSL 包不会更新它；报告者在 Windows Server 2022 最新补丁上仍能复现，目前无修复版本。
4. 本机 `vhdmp.sys` 10.0.22000.1；Windows 11 21H2（build 22000）已停止支持。
5. 已卡住的块只能靠 compact（重写 vhdx、跳过未映射块）回收；`fstrim` 对已经 UNMAPPED 的块无效。

### 边界与坑

- **本机不再启用稀疏**；C 盘告警时直接走「非稀疏 + compact」。
- `--compact` 必须在非稀疏状态执行；顺序不能换：`set-sparse false` → `--compact`。
- `wsl --shutdown` 会断开全部 WSL 会话（opencode 会话也会掉），操作前保存工作。
- 稀疏的顺序有讲究：如果将来用，必须先开稀疏再删数据（删除时 discard 才即时回收）；先删后开 = 需要 fstrim，而本机 fstrim 会被 #42179 吞掉。
- 判断 vhdx 真实占用不能用资源管理器 / `Get-Item.Length`（那是逻辑大小）；用 `GetCompressedFileSizeW`（P/Invoke），或 `fsutil sparse queryrange` 汇总已分配范围（本机实测非管理员可跑）。
- `fstrim` 输出的是文件系统空闲空间总量（957.7 GiB），不等于实际回收量，别被数字误导。
- 内置 `--compact` 成功；兜底方案是管理员 `diskpart` → `select vdisk file=...` → `compact vdisk`。
- 容器重启策略：`workbench-pg` = unless-stopped（自启）；`txsql` / `redis` / `gjyw-mock` = no（需手动 start）。
- HNS `0x803b0017` 网络故障与稀疏操作无直接因果，按 WSL 网络故障处理：升级 WSL + hns/winsock/ip reset + 重启。

### 与 2026-11-24 记录环境的差异

| 项 | 本机（2026-12-04） | 上次记录（2026-11-24，B 机） |
|---|---|---|
| Windows | Win11 专业版 21H2 build 22000 | Win11 家庭版 build 26300 |
| WSL | 3.0.5.0 | 2.4.13 |
| vhdx 路径 | `C:\WSL\Ubuntu\ext4.vhdx` | `%LOCALAPPDATA%\wsl\{GUID}\ext4.vhdx` |
| 磁盘 | C 233G SSD + D 1.8T HDD | C 300G，D 565G 空闲 |
| 稀疏结果 | **不可用**（#42179） | 可用，C 空闲 105.4→114.1G |
| 采用方案 | 非稀疏 + compact | 稀疏 + prune |

### 验证与来源

- 执行日期：2026-12-04；数值均为本机实测输出。
- 关键命令：`df -h /`、`lsblk -D`、`docker system df`、`fsutil sparse queryflag`、`fsutil sparse queryrange`、`GetCompressedFileSizeW`（P/Invoke）、`Get-PSDrive C`。
- 上游依据：microsoft/WSL #42179（TRIM 泄漏，Open）、#41726（3.0.2 恢复实验性稀疏）、#12103（稀疏不生效历史反馈）。
- 执行记录（工作区）：`z_archive/artifacts/wsl-cleanup/README.md`。
- 通用手册：[C 盘空间清理与 WSL 磁盘运维](wsl-c-drive-cleanup.md)。

## 待办

- 暂无
