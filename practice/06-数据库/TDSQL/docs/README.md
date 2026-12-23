# TDSQL / TXSQL（MySQL 协议系）知识入口

> 与 `openGauss/` 目录并列的数据库主题区。
> 现场形态：**TDSQL 主备**，内核 = **TXSQL**（腾讯自研 MySQL 内核分支，
> 100% 兼容原生 MySQL；开源于 `OpenTenBase/TXSQL`，验证镜像 txsql-mysql_8.0.30）。
> 银行交付接入示例为多组 proxy:port（同一 set 的无状态网关，一主两备 3 节点 ↔ 3 组
> proxy）+ JDBC 直连模式驱动。Go 侧 rbproxy 多入口建连已于 2026-11-05 归档
> （1.7.1 起只消费第一候选）；源码与重新启用指南见工作区
> `z_archive/source/rbstorage/rbproxy/README.md`。

## 文档清单

| 文档 | 内容 |
|---|---|
| [tdsql-方言差异与踩坑集.md](tdsql-方言差异与踩坑集.md) | MySQL 系 vs openGauss 的方言差异 + 本平台实战踩坑（现象/根因/解决）全文；含解法模式总结 |

## 相关资源

- **rbstorage 模块**（`/mnt/d/platform/z_rb/rbstorage`，module `codeup.aliyun.com/638574b811e7e265d480be8a/rbstorage`）：
  - DDL：各业务仓按方言维护两套完整 DDL 直接执行（2026-11-05 起 `schemaexec` 已移除；表严格、MySQL 索引只忽略 1061/1091）
  - `testenv` 已迁出、由各业务仓自持
- **全局 skill `tdsql-ops`**：TDSQL 操作速查（结论与命令），触发即加载
- **run-local skill**：`txsql.sh` 起 TXSQL 容器（端口 3307，镜像从工作区 `txsql-mysql_8.0.30.img` load）
- 跨库字符序对照：`openGauss/docs/og-通用-大小写与字符序.md`（PG 格式/B 格式/MySQL 三态矩阵）
