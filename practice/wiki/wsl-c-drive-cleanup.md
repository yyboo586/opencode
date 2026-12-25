---
title: C 盘空间清理与 WSL 磁盘运维
type: reference
topic: wsl-disk-cleanup
date: 2026-10-11
updated: 2026-12-25
repo: practice
summary: WSL 磁盘清理、vhdx 稀疏化/compact（含 #42179 回退）与旧发行版清理操作手册
tags: [WSL, WSL2, vhdx, Docker, 磁盘清理, compact, 迁移, sparse, unregister]
---

# C 盘空间清理与 WSL 磁盘运维

> 两台机器实测，命令按需对照：
> - **A（2026-10-11 首次记录）**：WSL2（Ubuntu 24.04，wsl 2.7.3）+ 原生 docker，vhdx 落 `C:\WSL\Ubuntu\ext4.vhdx`；C 盘 SSD、D 盘机械盘（2026-08-20 曾 C→D→C 迁移，最终定盘 C）。
> - **B（2026-11-24 补充）**：Win11 家庭版 build 26300，WSL **2.4.13**，Ubuntu 26.04，vhdx 落 `C:\Users\<用户>\AppData\Local\wsl\{GUID}\ext4.vhdx`；C 盘 300G、D 盘 565G 空闲。

## 事实

### 适用场景

- C 盘告警（本例 233G 已用 222G，剩 11G / 96%）；
- WSL 内删了文件，但 Windows 侧 C 盘空间没回来；
- Docker 镜像、容器、Build Cache 占用过大；
- vhdx 动态膨胀，需要 compact 回收空洞；或希望删文件后自动回收（稀疏 vhdx，§9）；
- 换盘 / 瘦身，需要迁移 WSL 发行版；清理不再使用的旧发行版（§10）。

### 前置条件

- WSL2 + 原生 docker（非 Docker Desktop）；A 机实测 Ubuntu 24.04 / wsl 2.7.3，B 机实测 Ubuntu 26.04 / wsl 2.4.13。
- compact 与迁移步骤需要 **Windows 管理员终端**；`wsl --shutdown` 会断开所有 WSL 会话。`wsl --manage --set-sparse` 与 `wsl --unregister` 不需要管理员。
- 稀疏 vhdx（§9）要求 WSL ≥ 2.0，且根文件系统挂载带 `discard`（B 机默认带，见 §9 核查命令）。
- 先定位 vhdx 路径：

```bash
reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Lxss /s
```

- **不可清理**：`/tmp/opencode`（会话运行目录）、`~/.cache/opencode/`（opencode 运行目录）。
- 迁移前先导出 tar 作为唯一安全网；验证全过才可删除。

### 步骤

#### 1. 定位 C 盘空间构成

2026-10-11 告警实测：

| 项 | 大小 | 说明 |
|---|---|---|
| `C:\WSL\Ubuntu\ext4.vhdx` | **117G** | 大头，占 53%。内部：Docker ~90G + `/home/yyboo` 27G |
| pagefile.sys | 4.8G | 可选移 D/E 盘 |
| 用户 Temp | 3.3G | 随手清 |
| Windows + 程序 | ~97G | 常规占用，无单一大户 |

**核心机制**：vhdx 是动态扩展虚拟磁盘——需要空间自动涨，内部 ext4 删文件后**不会自动缩**。两条路让 C 盘拿回空间：① Windows 侧 compact（§6）；② 开稀疏 vhdx，删除即自动回收（§9，WSL 2.0+）。只清文件不做这两步 = 白干。

#### 2. 清理 Docker 镜像与容器

现状：镜像 75 个 64.2G（dangling 18 ≈12G）、容器 23 个 23.5G（19 个停止）、Build Cache 6.11G、卷 13 个 2.88G。

用户决策（两轮澄清后定稿）：**清除 rb 业务镜像**——本地可构建、无存档价值：rblogserver / rbedgeserver / rbiotserver / rbiotdataserver（全 tag）+ opengauss:7.0.0-RC3（一次性镜像，此后不会再出现）+ 首轮已删的 rbruleserver / rbpowermeter / center-server / infopublic；**保留**：测试基础设施（mysql/mongo/tidb/nacos/emqx/jaeger/tdengine/旧redis）、杂项（alpine/anolisos/binfmt/basecheck/bc3/db-client/local-mock/log-server-mvp）、opengauss:7.0.0 正式版；运行中容器一律不动。

```bash
docker container prune -f        # 停止/Created 容器（probe_*/smoke-*/mock-*/测试DB）
# 首轮清（口径理解偏差）：未点名 rb 系
docker images --format '{{.Repository}}:{{.Tag}}' \
  | grep -E '^(rbruleserver|rbpowermeter|center-server|infopublic):' \
  | xargs -r docker rmi
# 补批（用户澄清后）：rb 业务镜像本地可构建，全 tag 清（tag 随版本演进变化，勿写死 tag）
docker images --format '{{.Repository}}:{{.Tag}}' \
  | grep -E '^(rblogserver|rbedgeserver|rbiotserver|rbiotdataserver):' \
  | xargs -r docker rmi
docker rmi opengauss:7.0.0-RC3   # 一次性镜像；正式版 7.0.0 保留
docker builder prune -a -f       # default builder（实测回收 0）
docker buildx prune --all -f     # 大头在 buildx builder（rbedge-buildx0），--all 全清
docker image prune -f            # dangling
```

结果：镜像 64.2G→**34.25G**（75→29）、Build Cache→0、`/dev/sdd` 103G→**63G**（累计 -40G）。容器 23→3（compact 前 `wsl --shutdown` 的副作用：txsql/redis Exited，daemon 重启后不自动起——本机无 restart 策略，需手动起）。

口径坑（containerd image store）见「失败处理」。

**B 机口径补充（2026-11-24）**：

- `docker system df` 的 `RECLAIMABLE` 会把**有 tag 但没有容器在用**的镜像全部算进去，不能据此跑 `-a`：本例 19 个镜像 21.63 GB 全标可回收，其中 `opengauss:7.0.0`（4.91 GB）、`txsql-mysql:8.0.30`（3.31 GB）、`nacos`、`jaeger` 是测试环境镜像，`-a` 删掉后要重拉 10 GB 以上。
- 安全组合：`docker image prune -f`（只清悬空）+ `docker builder prune -f` + `docker volume prune -f`。本例悬空镜像 10 个约 8.8 GB、build cache 6.9 GB、未用卷 1.344 GB，合计约 17 GB。
- `docker volume prune` 默认只清**匿名**未用卷，命名卷（如 `nacos-dns-data`）会保留；连命名卷一起清才加 `-a`。
- build cache 想长期封顶（否则会再涨回 6.9 GB），往 daemon.json 加 `builder.gc`，注意保留既有字段：

```bash
sudo cp /etc/docker/daemon.json /etc/docker/daemon.json.bak
sudo python3 -c "import json; p='/etc/docker/daemon.json'; d=json.load(open(p)); d['builder']={'gc':{'enabled':True,'defaultKeepStorage':'10GB'}}; json.dump(d,open(p,'w'),indent=2)"
sudo systemctl restart docker
```

#### 3. 清理 WSL 内文件

```bash
go clean -modcache                        # ~/go 3.3G→188M
rm -rf ~/.cache/go-build ~/.cache/yarn ~/.cache/goimports ~/.cache/gopls \
  ~/.cache/pip ~/.cache/golangci-lint ~/.cache/typescript ~/.cache/node \
  ~/.cache/ms-playwright ~/.cache/puppeteer     # .cache 6.1G→492M
rm -rf ~/nacos-logs                       # 2G 轮转日志
rm -rf ~/.npm/_cacache                    # 1.4G
sudo apt clean
```

- **`~/.cache/opencode/` 不可清**（opencode 运行目录）。
- playwright/puppeteer 浏览器二进制清掉后，下次 UI 测试 `npx playwright install` 自动重装。

#### 4. 判断 /tmp

`du -h --max-depth=1 /tmp | sort -rh`：本例 682M 中 664M 是 `/tmp/opencode`（会话运行目录不可动），其余为 socket/systemd-private（4K 级）——**无可清理项**。/tmp 不建议当清理目标。

#### 5. 清理 Windows 侧临时文件

```bash
rm -rf /mnt/c/Users/Administrator/AppData/Local/Temp/*   # 3.3G→87M，占用中的自动跳过
```

#### 6. compact vhdx

Windows **管理员**终端（会断开所有 WSL 会话）：

```text
wsl --shutdown
diskpart
select vdisk file="C:\WSL\Ubuntu\ext4.vhdx"
compact vdisk
exit
```

实测（2026-10-11）：vhdx 117G→**73G**（内部数据 69G，空洞回收干净），C 盘可用 11G→**57.1G**。补批清 rb 业务镜像后内部又降至 63G（vhdx 仍 73G），存在新空洞——**可再次 compact** 回收 ~10G。

> 路径按机不同：A 机 `C:\WSL\Ubuntu\ext4.vhdx`，B 机 `C:\Users\<用户>\AppData\Local\wsl\{GUID}\ext4.vhdx`；一律以「前置条件」的 `reg query` 结果为准。

#### 7. 维护节奏

- 未开稀疏（§9）：密集测试（多次 up/down）后、C 盘告警时、每周例行 → compact；每次 `down` 后没必要。
- 已开稀疏：不需要例行 compact，删除后自动回收；只需偶尔清 docker 悬空镜像与 build cache（§2）。

#### 8. 发行版迁移（可选，历史方法）

> 2026-08-20 实战（92G→61G）迁移过，现定盘 C 不再迁。方法留档：适用于换盘/瘦身（export/import 天然剔除空洞）。

| 步骤 | 命令 |
|---|---|
| 关闭 WSL | `wsl --shutdown` |
| 导出（目标目录需先建） | `wsl --export Ubuntu D:\wsl-backup\ubuntu.tar` |
| 注销原系统（备份在先，安全） | `wsl --unregister Ubuntu` |
| 导入到新盘 | `wsl --import Ubuntu D:\WSL\Ubuntu D:\wsl-backup\ubuntu.tar --version 2` |

- 默认用户无需处理：`/etc/wsl.conf` 的 `[user] default=yyboo` 随导出保留自动生效。
- 迁移 tar 是唯一安全网，**验证全过才可删**；tar 体积 ≈ vhdx 内部实际数据量（勿按“看起来更小”预估目标盘空间）。

#### 9. 稀疏 vhdx（WSL 2.0+，替代周期性 compact）

- **机制**：vhdx 动态扩展，删文件后不会自己缩。根文件系统挂 `discard` 时，ext4 删块会通知宿主释放 vhdx 内的块，但普通 vhdx 文件仍不缩。`--set-sparse true` 把 vhdx 转成稀疏文件，此后删除即自动回收，不必再手动 compact。
- **前提**：WSL ≥ 2.0（B 机 2.4.13 实测支持）；根挂载带 `discard`。核查：

```bash
cat /proc/mounts | awk '$2=="/"'
lsblk -D -o NAME,DISC-GRAN,DISC-MAX
```

- **步骤**（Windows 侧，普通权限即可）：

```powershell
wsl --shutdown
wsl -l -v
wsl --manage Ubuntu --set-sparse true
```

- **验证**：

```powershell
fsutil sparse queryflag "C:\Users\<用户>\AppData\Local\wsl\{GUID}\ext4.vhdx"
Get-PSDrive C | Select-Object @{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}
```

  - 输出「该文件已设为稀疏」即生效。
  - `Get-Item .Length` 仍是**逻辑大小**（本例仍显示 43 GB），别拿它判断效果；看 C 盘空闲或 `fsutil sparse queryflag`。
  - `fsutil volume filelayout <vhdx>` 能看真实分配，但**需要管理员**，非提权报「拒绝访问」。
- **回滚**：`wsl --manage Ubuntu --set-sparse false`。
- **与 compact 的关系（2026-11-24 实测）**：开 sparse 后**不需要也不能**再跑 diskpart `compact vdisk`——转换本身已回收空闲块，且 compact 在稀疏 vhdx 上会失败。如果确需 compact（比如想回到非稀疏形态），顺序应为 `--set-sparse false` → `wsl --shutdown` → compact → 按需 `--set-sparse true`（此顺序未实测，标注待验证）。
- **B 机实测**：转换成功（`fsutil sparse queryflag` 报已稀疏）；转换+随后 docker prune（build cache 6.9 GB + 部分镜像，内部 35→27 GB）后 C 盘空闲 105.4 → **114.1 GB**，全程未跑 compact——`discard` 自动回收生效。
- **兜底**：转换后空间没明显回来，先回非稀疏再走 §6 的 diskpart `compact vdisk`（稀疏状态下 compact 会失败）。转换本身要重写整个 vhdx（本例 43.66 GB，数分钟），期间别中断，C 盘需临时余量。

#### 10. 删除不再使用的发行版

`wsl -l -v` 里 Stopped 的旧发行版常占 10G+，`.wslconfig` 不会自动清。删除前先确认没有独有数据：

```bash
wsl.exe -d Ubuntu-22.04 -- df -h /
wsl.exe -d Ubuntu-22.04 -- du -sh /home/*
wsl.exe -d Ubuntu-22.04 -- git -C /home/<user>/<repo> status -sb
```

- 有独有内容先备份，两种粒度：关键文件 `cp -r` 到 `D:\backup\`；整机 `wsl --export Ubuntu-22.04 D:\backup\ubuntu2204.tar`（体积 ≈ vhdx 内部数据量）。
- 删除（**不可逆**）：

```powershell
wsl --unregister Ubuntu-22.04
wsl -l -v
```

- 实测（2026-11-24）：vhdx 9.99 GB → C 盘空闲 **95.7 → 105.6 GB**；`HKCU\Software\Microsoft\Windows\CurrentVersion\Lxss` 条目消失；备份清单 44 MB（`.ssh`、`.gitconfig`、`.git-credentials`、`.bash_history`、`/home/www`、`platform`、`gfast-mandate-ui`）。
- 收尾：`%LOCALAPPDATA%\Packages\CanonicalGroupLimited.Ubuntu22.04LTS_*` 可能残留 0 字节空目录，可手动删。

### 验证

- **A 机（2026-10-11）**：C 盘可用空间 11G → compact 后 **57.1G**；镜像 75→29、容器 23→3；vhdx 117G→**73G**，内部 `/dev/sdd` 103G→63G。
- **B 机（2026-11-24）**：删旧发行版 C 盘 95.7 → 约 105.5 GB（`Lxss` 仅剩 `Ubuntu`）；builder prune + 稀疏化后 **114.1 GB**（内部 35→27 GB；vhdx 逻辑大小 43.66 GB 不变属正常）；`fsutil sparse queryflag` 报已稀疏，全程未跑 compact。
- **B 机剩余可回收**：10 个悬空镜像约 8.5 GB（`docker image prune -f`）+ 匿名空卷 1.34 GB（`docker volume prune -f`，命名卷 `nacos-dns-data` 会保留）。
- **DESKTOP-7B2DOU6（2026-12-04，Win11 21H2 / WSL 3.0.5）**：稀疏 vhdx 受上游 bug `#42179` 影响不可用，回退「非稀疏 + `wsl --manage --compact`」后 vhdx 81.6G→51.3G（-30.3G）、C 盘空闲 33.3G→**69.5G**（+36.2G）。
- 迁移后验证清单：`wsl -l -v` Running/v2、systemd `is-system-running`、docker `is-active` + volume 完整、网络/挂载/数据。

### 失败处理

| 现象 | 处理 |
|---|---|
| `docker system prune` 后 vhdx 会缩 | 不会：只释放 vhdx 内部 ext4 空间，文件不缩，须 compact 或开 sparse。 |
| compact 必须 `attach vdisk readonly` | 实测 select 后直接 `compact vdisk` 即可。 |
| vhdx 膨胀是 bug | 不是：动态扩展格式的设计行为，密集 up/down 后定期 compact 或开 sparse。 |
| Docker Desktop 磁盘位置改 D 盘会迁移已有数据 | 不会（历史坑；当前已用原生 docker，不适用）。 |
| `container prune` 报 reclaimed 0B 但容器已删 | containerd image store 口径：可写层并入镜像层随删 GC，实收 ~10G。 |
| 删容器后数据卷全变 orphan | 13 个 2.74G；`docker volume prune` 会清掉测试数据，慎跑（默认只清匿名卷）。 |
| `wsl --shutdown` 后 txsql/redis 不自动起 | 本机无 restart 策略，需手动起。 |
| playwright/puppeteer 浏览器二进制被清 | 下次 UI 测试 `npx playwright install` 自动重装。 |
| 迁移 tar 被提前删除 | 迁移 tar 是唯一安全网，验证全过才可删。 |
| `docker system df` 显示大量 reclaimable 就 `prune -a` | 别：它把「有 tag 但无容器」也算可回收，会误删测试镜像；只用 `image prune`（悬空）。 |
| `--set-sparse true` 后 Windows 看到的大小没变 | 正常：`Get-Item.Length` 是逻辑大小，看 `fsutil sparse queryflag` 或 C 盘空闲。 |
| 开 sparse 后跑 diskpart `compact vdisk` 失败 | 预期：稀疏文件与 compact 冲突，且已不需要；要 compact 先 `--set-sparse false`（顺序未实测）。 |
| `exit` 后执行 diskpart / sparse 报占用 | 用 `wsl --shutdown`，不是 `exit`；`wsl -l -v` 确认全部 Stopped。 |
| 家庭版找不到 `Optimize-VHD` | Hyper-V 模块不可用，改用 diskpart `compact vdisk`。 |
| `fsutil volume filelayout` 报「拒绝访问」 | 需要管理员终端；非提权只能用 `fsutil sparse queryflag`。 |
| `.wslconfig` / FlClash TUN 网络冲突 | 见「相关档案」中的踩坑记录。 |
| Win11 21H2 / WSL 3.0.5 开启稀疏 vhdx 失败（上游 `#42179`） | 回退 `--set-sparse false`，改走非稀疏 + `wsl --manage --compact`（或 diskpart `compact vdisk`）。 |

### 相关档案

- `08-Docker/踩坑记录.md` §六~九：`.wslconfig`/`wsl.conf` 版本兼容、FlClash TUN 网络冲突（仍维护）。
- 原 WSL2 卡死排查（dxgkrnl 超时/DNS 泄漏/vhdx 锁）决策树：git 历史 `08-Docker/docs/WSL2卡死排查.md`（2026-10-11 删除）。
- 原 Docker Desktop 时代 vhdx 压缩记录：git 历史 `08-Docker/docs/wsl.md`。
