---
title: Docker 多阶段构建
type: doc
domain: Docker
tags: [Docker, 多阶段构建, Dockerfile, 镜像体积, 构建优化]
summary: Docker 多阶段构建：原理、Dockerfile 写法与镜像体积优化实战。
---

# Docker 多阶段构建

## 是什么

Dockerfile 中写多个 `FROM` 语句，每个 `FROM` 开启一个独立构建阶段，可基于不同基础镜像。阶段之间通过 `COPY --from` 传递产物。

## 为什么需要

编译类语言（Go、Java、C++ 等）的构建环境需要完整的工具链（如 Go 工具链、JDK），镜像可能几个 G。运行时只需要编译产物（几十 MB）。多阶段构建让最终镜像只包含运行所需的最小文件。

## 工作原理

```
第一阶段（构建阶段）：FROM golang:1.20 AS builder
  → 使用带完整编译工具的大镜像
  → 安装依赖、编译
  → 产生二进制文件

第二阶段（运行阶段）：FROM alpine:latest
  → 复制第一阶段产生的二进制文件
  → 只保留精简的运行环境
  → 最终镜像几十 MB
```

每个 `FROM` 独立拉取镜像，独立执行。上阶段不需要的东西不会带到下阶段。

## 示例

```dockerfile
# 第一阶段：编译
FROM golang:1.20 AS builder
WORKDIR /app
COPY . .
RUN go build -o server main.go

# 第二阶段：运行
FROM alpine:latest
COPY --from=builder /app/server /server
CMD ["/server"]
```

## 关键点

- **每个 FROM 是独立阶段**，可独立拉取不同基础镜像
- **阶段间通过 `COPY --from=<阶段名>` 传递产物**
- **最终镜像只包含最后一个 FROM + 显式复制进来的文件**
- **核心价值**：构建镜像可能很大，但运行时镜像只保留产物，可小到几十 MB
