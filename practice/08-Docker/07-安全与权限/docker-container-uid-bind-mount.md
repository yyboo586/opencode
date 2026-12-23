---
name: docker-container-uid-bind-mount
description: 容器默认 root / bind mount 的 uid 直通 / 拆除清理权限机制（含“安装用部署用户、拆除要 root”口径）
metadata:
  node_type: memory
  type: reference
  date: 2026-10-11
  repo: Deployment
---

# Docker 容器 uid 与 bind mount 属主：拆除清理权限问题

> 来源：2026-10-10/11 中央服务器 1.7.0-成都银行包烟测“清空重来”实战（php 容器 `--user` 结论见包内 `README.md` §三「运行身份」）。
> 一句话：**容器默认 root 运行 + bind mount 的 uid 直通 ⇒ 容器运行期产物在主机上属 root/www-data；普通账户（哪怕在 docker 组）删不掉；含挂载的容器拆除必须 root。**

## 一、触发案例（前因后果）

- 场景：烟测后执行 `sh/delete_all_data.sh` 清空重来，执行者是普通部署账户（非 root）。
- 三个现场现象（原样）：
  1. polkit 三连认证弹窗（`org.freedesktop.systemd1.manage-units / unit-files / reload-daemon`）——`systemctl stop/disable rbsystem`、`daemon-reload` 被逐条授权；
  2. `rm: 无法删除 .../php/www/app/runtime/log/*.log：权限不够`——php 容器运行期写的日志文件；
  3. 脚本 `set -euo pipefail` 在 php 目录处中止 → 后续目录（含 `.install_state`）都没清 → 重跑 install 会跳过导库（状态不一致的隐性坑）。
- 根因不是脚本坏了：`delete_all_data.sh` 头部注释本就写明“root 执行”，只是**没有 root 自检**（改进项，见关联分析文档）。

## 二、机制（五条）

1. **容器默认 uid 0**：镜像无 `USER` 指令、`docker run` 无 `--user` 时，容器 PID1 就是 root。
   - 核对：`docker exec <c> id`；`docker inspect <c> --format '{{.Config.User}}'`
2. **bind mount 与 uid 直通**：`-v 主机目录:容器目录` 后，容器内写入 = 借主机内核直接落盘；**默认无 userns-remap ⇒ 容器 uid 0 = 主机 uid 0**。文件属主取决于“写它的进程 uid”。
3. **运行期文件权限的时点问题**：
   - 安装脚本里的 `chmod -R 777` 只覆盖“当时已存在”的文件；运行期新建目录走进程 umask（root 022 → 755）；
   - **删除文件靠父目录的写权限**（POSIX）：运行期由 root 以 755 新建的目录，普通账户连里面的文件都删不掉（与文件自身权限无关）。
   - 同包对照：`install_nacos.sh` 加了 `--user "$(id -u):$(id -g)"` → 挂载内文件属主=部署用户，可删；php/rule/powermeter/rblog 等未加（php 不可加的原因见分析文档）。
4. **docker 组 ≈ 事实 root**：普通账户的 `docker` CLI 只是经 `/var/run/docker.sock` 向 root 身份的 dockerd“下单”，由 dockerd 创建容器——所以“普通用户能让进程以 root 跑”。
   - 安全含义：socket = root 通道（容器逃逸经典向量）；能力差异：容器内 root 受 capabilities/namespace/cgroup 约束，但**文件 uid 直通**不受约束。
5. **普通账户“局部提权”的边界**：
   - polkit 弹窗只对**那一条 systemctl 调用**授权，同脚本里的 `rm`/`pkill` 不会跟着提权；
   - `pkill` 只能杀**同 uid** 进程（杀不掉别的用户起的进程）；
   - `crontab -r` 只清**执行者自己**的表（root 跑清 root 表）。
6. **`--user` 只换 uid、不带权限；bind mount 是宿主权限的唯一接通道**（2026-10-15 成都银行现场实锤沉淀）：
   - `--user 1000` 仅让进程以 uid 1000 跑，**不会把部署用户的宿主权限注入容器**；内核判权限只看"目标路径属主 vs 进程 uid"，与该用户在宿主机能干什么无关。
   - 两分区结论：
     ```
     容器内进程 (uid=1000)
     ├─ 写挂载路径（有 -v）→ 内核实写宿主预建目录（属主 1000）→ ✅
     │   ★"部署用户对部署目录有权限"只在【挂载把两者接通】时生效
     └─ mkdir 未挂载路径 → 写的是镜像层（Dockerfile 构建时 root:root 755）→ ❌ EACCES
         ★ 宿主部署目录权限再大也管不到——两套互不相通的文件系统
     ```
   - 推论：加 `--user` 后，服务运行期写的**每一个**可写目录都必须挂载（"可写路径全部宿主挂载"模式，宿主 mkdir + `-v` 成对）；不加 `--user` 则进程 root 全镜像可写（php/infopublic 不报错的原因，也是去 root 化的代价与收益分界）。
   - 实例：nacos `/home/nacos/data`（10-11 0.121）、rblog `cache/` + rbiotserver `nacos//fireware//devicelog//upload//export/` + rbiotdataserver `nacos/`（10-15 现场），详见包内 `README.md` §三「运行身份」与 §七。

## 三、操作口径（本包约定）

- **安装 = 部署用户（docker 组）**；**拆除 = root**（`sh/delete_all_data.sh` 设计即 root：清容器运行期 root 产物 + `/usr/lib/systemd/system` 单元 + `/etc/logrotate.d`）。
- 正确拆除（root 重跑 + 复核三连）：
  ```bash
  sudo bash -c 'cd <包目录> && INSTALL_DIR=<安装目录> bash sh/delete_all_data.sh'
  sudo pkill -x npc; sudo pkill -x rbDockerUpgrade
  # 复核：
  ls -la <安装目录>          # 预期：只剩包目录
  docker ps -a               # 预期：无残留容器
  pgrep -a -x npc; pgrep -a -x rbDockerUpgrade || true
  ```
- 一句话判断法则：**凡容器运行期写过挂载目录，拆除别指望普通账户**。

## 四、延伸

- 三种缓解手段：`dockerd userns-remap`（全局 uid 重映射，改造面大）/ `docker run --user`（逐容器，需服务可运行在非 root）/ 镜像 `USER` 指令（构建期固化）。
- **特权端口修正**：<1024 端口不是非 root 的障碍——Docker ≥20.10 容器内默认 `net.ipv4.ip_unprivileged_port_start=0`（实测 uid 1000 可绑 :80，见分析文档）。
- 姊妹知识点：docker-proxy“就绪假活”——对宿主端口的 TCP 连接在容器网络代理层就可能返回成功，`install_*.sh` 的 `port_open` 就绪等待有假阳性风险（`install_center_server.sh` 已注明并改用真实 HTTP 探测）；同类就绪检查应以真实协议/HTTP 应答为准。

## 五、附录

- 涉及文件（1.7.0-成都银行包）：
  - `arm/sh/delete_all_data.sh`（头部“root 执行”注释；`set -euo pipefail`；`DIRS_TO_REMOVE` 列表 + `rm -rf` 循环；无 root 自检）
  - `arm/sh/install_php.sh`（4 处数据挂载 + `chmod -R 777` + `docker run` 无 `--user`）
  - `arm/sh/install_nacos.sh`（`--user "$(id -u):$(id -g)"` 对照先例）
- 脱敏：涉及现场网络地址一律按 `192.168.x.x` 示例书写。
- 关联：包内 `README.md` §三「运行身份」与 §七（php 保持 root、可写路径清单）。
