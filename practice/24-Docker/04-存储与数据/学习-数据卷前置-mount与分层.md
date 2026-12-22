---
title: 数据卷前置学习 - mount 与镜像分层
type: task
domain: Docker
tags: [Docker, 学习计划, mount, shadowing, tmpfs, overlay2, 镜像分层, VOLUME, 前置知识]
summary: >
  读《数据卷与持久化.md》§3-§5 卡住时的前置补强计划：30 分钟动手体验 Linux mount +
  shadowing，建立"路径前缀路由"和"VOLUME 后 RUN 被遮盖"的内核直觉。含练习命令、
  关键问题、答案区、完成判定清单。
---

# 数据卷前置学习 - mount 与镜像分层

> **用途**：读 [数据卷与持久化.md](数据卷与持久化.md) §3-§5 卡住时，按本计划补 mount 前置。
> 这是过程文档，记录学习推进，不是知识文档。

---

## 一、为什么有这个计划

读《数据卷与持久化.md》§3-§5 卡住的根因不是"看不懂中文"，是缺两块前置：

| 前置 | 影响章节 |
|---|---|
| **Linux mount 语义**（最核心） | §3.2 路径前缀路由 / §4 同路径覆盖 / §5.1 shadowing / §5.2 路径不一致 |
| **Docker 镜像分层 + overlay2** | §3.1 绕过 overlay2 / §5.1 因果链 |

本计划先补第一块（mount），用 30 分钟动手建立直觉。第二块（分层）等第一块过关后再补。

🤔 来源：基于《数据卷与持久化.md》§3.2 / §5.1 章节结构的逻辑推理

> **决策记录**（2026-06-29）：
> - **做了什么**：把 mount 学习计划写成独立过程文档，而非塞进《数据卷与持久化.md》
> - **原因**：原文档主题是 Volume 持久化，混入 mount 练习会冲淡焦点；独立文档方便后续追加练习答案与反思

---

## 二、30 分钟练习：体验 mount + shadowing

> **环境**：WSL2（真 Linux 内核，能做）。需要 `sudo`。
> **目标**：做完能用自己的话解释 §3.2 和 §5.1。

### 第一站 · 观察挂载表（5 分钟）

```bash
cat /proc/mounts | head -20
df -h
```

**思考题（先想，不查）**：

1. `df -h` 输出最右一列 "Mounted on" 是什么意思？
2. `/mnt/c`、`/mnt/d` 是 Windows 盘的内容，它们怎么"出现"在 Linux 路径树里的？

**我的回答**：
- Q1: （待填）
- Q2: （待填）

---

### 第二站 · 亲手挂一个 tmpfs（15 分钟，最关键）

```bash
mkdir -p /tmp/voltest
echo "底层内容" > /tmp/voltest/file.txt
ls /tmp/voltest                  # 看到 file.txt

sudo mount -t tmpfs none /tmp/voltest
ls /tmp/voltest                  # 空了！

echo "卷里的内容" > /tmp/voltest/new.txt
ls /tmp/voltest                  # 只有 new.txt

sudo umount /tmp/voltest
ls /tmp/voltest                  # file.txt 回来了，new.txt 没了
```

**做完回答这四个问题（写下来）**：

1. 挂载前 `file.txt` 在哪个文件系统？挂载后它被删了吗？
2. 挂载后为什么 `file.txt` 看不到了？（它还在原处，只是看不见）
3. 卸载后 `file.txt` 为什么回来了？`new.txt` 去哪了？
4. 这套"挂上 → 遮盖 → 卸载 → 露出"的行为，对应《数据卷与持久化.md》§5.1 因果链里的哪一步？

**我的回答**：
- Q1: （待填）
- Q2: （待填）
- Q3: （待填）
- Q4: （待填）

> 如果 `sudo mount -t tmpfs` 报错（少数情况有限制），把报错贴给 AI，换 `mount --bind` 备选方案（不能完整演示 shadowing，但能体验挂载语义）。

---

### 第三站 · 联系回 Docker（10 分钟）

回看 [数据卷与持久化.md](数据卷与持久化.md) §3.2 和 §5.1，回答：

1. `sudo mount -t tmpfs none /tmp/voltest` ≈ Docker 在 `docker run` 时做的哪件事？
2. 用自己的话（不要复制文档原句）解释：为什么 `VOLUME /data` 之后的 `RUN echo "world" > /data/file2.txt` 在容器里看不到？

**我的回答**：
- Q1: （待填）
- Q2: （待填）

---

## 三、完成判定（做到才算过关）

- [ ] §3.2 路径前缀路由：能用自己的话向非技术人员解释（不依赖文档原句）
- [ ] §5.1 shadowing 因果链：能复述"VOLUME 后的 RUN 为什么被遮盖"完整链路
- [ ] 决定下一步：
  - [ ] 补第二块前置（镜像分层 + overlay2）
  - [ ] 或继续推进 §4 -v 交互、§5.2 opengauss 案例

---

## 四、进度记录

| 日期 | 动作 |
|---|---|
| 2026-06-29 | 创建学习计划，待执行第一站 |

---

## 五、关联文档

- [数据卷与持久化.md](数据卷与持久化.md) —— 主学习对象，§3-§5 是本计划要攻克的目标
