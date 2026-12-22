# 部署容器（非 root + 目录挂载）

> 场景：部署独立持久化 openGauss 实例（数据落宿主目录，容器可重建）。本文件是部署步骤、参数与文件系统红线的唯一真相源。

> 独立持久化实例：数据落宿主目录，容器可重建。日常测试环境走 `run-local` skill（容器名 `opengauss`、端口 5432 相同，二者互斥；部署前先停并改名旧容器）。镜像 `opengauss:7.0.0`（本地已有；无则先 pull/load）。

**前提**：`opengauss` 已被 run-local 实例占用时，停并改名（不删，保留原数据；该实例无卷，删了即丢）：

```bash
docker stop opengauss && docker rename opengauss opengauss-old
```

**1) 准备宿主目录**（必须在 Linux 原生块设备文件系统，ext4/xfs）

```bash
HOST_DATA="$HOME/opengauss-data"
sudo mkdir -p "$HOST_DATA"
sudo chown 70:70 "$HOST_DATA"   # omm uid/gid
sudo chmod 700 "$HOST_DATA"
```

没有 sudo 时用一次性 root 容器代劳（本机实测可用）：

```bash
mkdir -p "$HOST_DATA" && docker run --rm --entrypoint bash -v "$HOST_DATA":/d opengauss:7.0.0 -c 'chown 70:70 /d && chmod 700 /d'
```

**2) 以 omm（uid 70）非 root 启动**

```bash
docker run -d --name opengauss \
  --user 70:70 \
  --privileged=true --shm-size=1g \
  -p 5432:5432 \
  -e GS_PASSWORD='Test@1234' \
  -v "$HOST_DATA":/var/lib/opengauss/data \
  opengauss:7.0.0
```

`--user 70:70` 即镜像内 `omm`。entrypoint 只在 root 启动时把 PGDATA chown 给 omm；非 root 启动会跳过该分支、直接以当前用户运行，所以第 1 步的属主必须提前就绪，否则初始化阶段 `chmod 700` 即失败退出。

**3) 就绪等待（最长 180s）**

```bash
for i in $(seq 1 60); do docker exec opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U gaussdb -d postgres -W 'Test@1234' -c 'SELECT 1'" >/dev/null 2>&1 && echo READY && break; sleep 3; done
```

**文件系统红线**（2026-11-19 本机实测）：

| 挂载点 | 结果 |
|--------|------|
| ext4（`$HOME`） | ✅ 正常：数据目录 70:70 / 700，容器进程 uid 70，gsql 可连 |
| 9p（`/mnt/d`） | ❌ 容器 root `chown` 返回成功但属主不变（仍 1000:1000 / 777） |
| tmpfs（`/tmp`） | ❌ `gs_initdb` PANIC：`Could not create file "global/pg_dw_meta": Invalid argument`（O_DIRECT 不支持） |

**其他要点**：

- `PGDATA=/var/lib/opengauss/data`；属主必须 `omm`(70:70)、权限 700。
- 挂载目录为 `70:70`+`700` 后宿主普通用户读不了，查看/备份用 `sudo`。
- `/docker-entrypoint-initdb.d/*` 只在 PGDATA **为空**时执行；复用已有数据目录会跳过初始化，不会重放建库 SQL。
- 启停：`docker stop opengauss` / `docker start opengauss`；不要删容器或清目录，数据只在宿主目录里。
- 初始账号 `gaussdb`（密码即 `GS_PASSWORD`）；`docker exec` 默认继承 `--user 70:70`，gsql 可直接执行。

## 来源与实证

> 「部署容器（非 root + 目录挂载）」小节为 2026-11-19 本机 `opengauss:7.0.0` 实证快照：`--user 70:70` + ext4 挂载部署成功（数据目录 70:70/700、进程 uid 70、gsql 可连）；9p（`/mnt/d`）上 chown 静默失效、tmpfs（`/tmp`）因不支持 O_DIRECT 导致 `gs_initdb` PANIC，两种失败形态均为实测。
