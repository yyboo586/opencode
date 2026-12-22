# 物理机硬件全检档案 — host-20261031（v1）

> **关联**：本机跑的所有性能测试结果（`results/d0/`、`results/d1/`）均以本档案为硬件出处。
> 旧机（8C/12G WSL2，D0 首测，数据在 `results/d0-wsl/`）不在本档案覆盖范围。
> 硬件或系统变更后需重检并升版本号（host-YYYYMMDD）。

## 一、主机与环境

| 项 | 值 | 采集来源 |
|---|---|---|
| OS | Ubuntu 24.04.4 LTS | /etc/os-release |
| 内核 | 7.0.0-28-generic | uname -r |
| CPU | AMD Ryzen 5 5600G，6 核 12 线程，单 NUMA | lscpu |
| CPU 频率 | 最大 4466 MHz，采集时 scaling 99% | lscpu |
| 缓存 | L1d 192K×6 / L2 3M×6 / L3 16M×1 | lscpu |
| 内存 | 30 GiB（采集时可用 23 Gi），swap 8G（/swap.img，未使用） | free / swapon |
| 系统盘 | **nvme0n1 铭瑄 Maxsun 1TB SSD**（931.5G）→ p3 LVM `ubuntu--vg-ubuntu--lv`（928.5G ext4）挂 `/` | lsblk |
| 第二盘 | nvme1n1 WD Blue SN570 500GB，**LUKS 加密，未挂载**（本测试不涉及） | lsblk |
| IO 调度器 | none（两块 NVMe 同） | /sys/block/*/queue/scheduler |
| Docker | 28.4.0 | docker --version |
| Go | 1.26.2 linux/amd64 | go version |
| openGauss 镜像 | `opengauss:7.0.0`，linux/amd64，image id `sha256:69563b83…`（本地 load，无 RepoDigest），created 2026-09-23 | docker inspect |

> 数据落盘点 = 系统盘 = Docker 数据卷所在盘（ext4，`rw,relatime`）。

## 二、磁盘实测（2026-10-31）

方法：dd 单流顺序 IO，`O_DIRECT` + `conv=fdatasync`，绕过页缓存；4G 文件，落在 `/`（即测试数据同盘）。

| 项 | 结果 |
|---|---|
| 顺序写 | **2.5 GB/s**（4.0 GiB / 1.72s，两次采样一致） |
| 顺序读 | **2.7 GB/s**（4.0 GiB / 1.59s） |

局限：单流顺序口径，无随机 IO / 队列深度维度（fio 未安装）；D1 写入吞吐（13k span/s 量级）远低于此盘上限，磁盘不太可能是瓶颈。

## 三、未采集项（无 root / 工具缺失）

| 项 | 原因 |
|---|---|
| 内存频率/插槽细节 | dmidecode 需 root（sudo 需密码） |
| NVMe SMART / 随机 IO | nvme-cli、fio 未安装 |
| CPU 微基准 | openssl 未安装 |

如需补全：`sudo apt install -y fio nvme-cli` 后重检升版。

## 四、关键原始输出

```
$ lscpu（摘要）
型号名称：AMD Ryzen 5 5600G with Radeon Graphics
每个核的线程数：2；每个座的核数：6；CPU(s)：12
NUMA 节点：1（CPU 0-11）；最大 MHz 4465.97；L3 16 MiB (1 instance)

$ lsblk（摘要）
nvme0n1 931.5G └─nvme0n1p3 928.5G LVM2_member └─ubuntu--vg-ubuntu--lv 928.5G ext4 /
nvme1n1 465.8G └─nvme1n1p3 462.7G crypto_LUKS

$ dd 写（两次）: 2.5 GB/s, 2.5 GB/s；dd 读: 2.7 GB/s（bs=1M oflag=direct conv=fdatasync / iflag=direct）
```
