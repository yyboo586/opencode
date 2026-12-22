---
type: analysis
date: 2026-09-03
status: 已闭环（2026-09-03，知识已迁移 og-通用-JSON与JSONB.md，tracking 原件保留过程记录）
repo: Practice
---

# openGauss JSONB 实测（TSL 迁移方案验证）

> 2026-11-04 归档：知识已迁移 `06-数据库/openGauss/docs/og-通用-JSON与JSONB.md`；本文保留过程记录。

> 背景：用户问 openGauss PG 兼容模式是否支持 JSONB、支持哪些操作、与 json 性能对比。上下文是 rbiotserver2 的 TSL（物模型）集合从 Mongo 嵌入式文档迁关系型的方案讨论（properties/events/services 三数组字段）。
> 产出：`06-数据库/openGauss/docs/og-通用-JSON与JSONB.md`（随 Git 归档，唯一事实源）。

## 一、第一轮测试被用户驳回（教训）

第一轮直接给了测试结果，用户指出应**先审测试方案再执行**。复审发现 8 处缺陷：

1. 每查询只跑 1 次，无重复采样（"快 55 倍"是虚假精度）
2. 缓存污染：json 查询先跑（缓存冷）、jsonb 后跑（缓存热），对比被混淆
3. GIN 索引未用 EXPLAIN ANALYZE 验证真被命中
4. 测试文档仅 40B，TSL 实际 KB 级，低估解析成本差异
5. 只测读，没测写和存储就下了"用 jsonb"的结论
6. `jsonb_build_object` 报错是签名不匹配 + HINT 提示加显式转换，未重试就断言"功能缺失"（修正：显式类型重试后仍不存在，结论碰巧站住，但过程不成立）
7. "json 不支持 @>" 是推测没实测（修正后：实测确认不支持）
8. "jsonb_path_exists 大概率不支持"纯推测（修正后：**实测支持**——差点漏掉最关键能力）

**流程问题**：plan mode 下执行了 CREATE/INSERT/DROP（临时表即建即删），属系统变更，应先征得同意。

修正后的测试方案（E0 环境断言 → E1 功能补测 → E2 读写存储三维对比 → E3 GIN 验证 → E4 数组语义）经用户批准后执行。

## 二、实测数据（2026-09-03，openGauss 7.0.0-RC3, test_db_pg）

数据源：Mongo `rbiot.tsl` 真实导出 44 条（中位 2.2KB / 最大 43.6KB 含 145 个 properties / 放大 432KB）。

- **jsonb vs json 读性能**：2KB 档快 2.2×，43KB 档快 7.7×，432KB 档快 5.1×——文档越大优势越大
- **jsonb 存储膨胀** +15~40%
- **GIN 索引**：`@>` 从 170ms → 0.3ms（~500 倍），EXPLAIN 确认 Bitmap Index Scan；写入代价**约 2 倍**（125ms→252ms，43KB×100 行）
- **RC3 缺失函数**：jsonb_build_object / jsonb_pretty / jsonb_agg / jsonb_path_query(_array) 不存在；jsonb_path_exists **可用**；绕法 json_agg::jsonb 实测通过
- **@> 数组部分匹配语义**：`jb @> '{"properties":[{"id":"x"}]}'` 等价 Mongo `{"properties.id": x}`，用 145/10 属性差异行验证精确命中

## 三、踩坑

- `\copy ... (FORMAT csv)` 遇 JSON 含 tab/引号必炸——**FORMAT text + ensure_ascii=True 生成 TSV**，jsonb 列导入后 `UPDATE SET jb = j::jsonb` 生成
- gsql heredoc 不进 stdin（-c 多条只执行最后一条，B1 已知），用 `-f` 文件
- `\o` 路径是容器内视角；`\gset` 不支持；`\timing` 输出在 stderr 需 `2>&1` 合并后 grep

## 四、待验证（已登记 README §二）

- json vs jsonb 纯写入对比未隔离测量
- `json_build_object(...)::jsonb` 绕法未实测

## 五、更新操作映射与并发语义补测（2026-09-03 追加）

用户追问 rbiotserver2 的数组单元素更新（$ 位置符/arrayFilters/$push/$pull）迁 jsonb 怎么办。补测 2 组：

1. **四类更新等价写法全部实测通过**：$push → `COALESCE(jb->'events','[]') || '[...]'`；$pull → 子查询重建数组（json_agg(json 版)::jsonb）；$ 位置符/arrayFilters → CASE 定位 + 嵌套 jsonb_set 重建数组
2. **并发语义关键发现**（双会话行锁实测）：
   - `SET jb = jsonb_set(jb,...)` 表达式引用旧值 → **原子合并**（B 基于 A 提交后新值计算），不需要乐观锁
   - 应用层读出→内存改→**整列字面量回写** → 丢失更新（B 的字段被覆盖），必须乐观锁
   - 推翻了此前"细粒度原子更新迁移后全丢"的结论：只有整列回写这一条路退化，①②③ 表达式写法保持原子

文档同步：og-通用-JSON与JSONB.md 新增 §六'（更新映射）/ §六''（并发语义），§六 能力对比表修正（❌→✅ 表达式写法原子），§七 复现脚本补第 4/5 步。

## 六、全仓特殊用法扫描（2026-09-03 追加）

用户追问"是否还有测试遗漏的特殊 Mongo 用法"。全仓 grep 扫描发现 7 处遗漏 + 1 处统计错误：

**遗漏的特殊用法**：
1. `$unwind`+`$match` 数组元素字段（Intercept/lua.go:189，唯一拆数组管道）→ jsonb_array_elements 展开
2. 两段式分页封装（utils/query_record.go，6 处 Aggregate 全来自它）→ COUNT + LIMIT/OFFSET
3. FindOne+SetSort 取最新一条（2 处）→ ORDER BY DESC LIMIT 1
4. `$regex`+`$options:"$i"`（5 处，含 log 集合子文档字段 payload.Payload）→ ILIKE；**子文档路径模糊查关系型不可直达，迁移决策点**
5. mgorus logrus 钩子直写 Mongo log 集合 → 独立迁移路径
6. 双 bson 包混用（mgo.v2/bson 的 bson.M 传 driver 方法，23 文件）→ 底层同 map[string]interface{} 所以能编译，迁移需统一
7. 写关注 majority → WAL 已覆盖，备查

**账号决策（2026-09-03 用户拍板）**：mgorus 日志钩子**不建独立账号**，rbiotserver2 + rbIotDataserver 公用一个账号（用户授予足够权限）。实测证据：`rbiot.test_user` 角色 readWrite@rbiot + dbAdmin@rbiot（非低权限）；admin 库无同名用户；mgo `Login` 认证库=业务库（`Source: db.Name`）；rbIotDataserver 配置走 Nacos（dataId `iot_data_server`），连接参数结构与 rbiotserver2 相同，连同一 `rbiot` 库。迁移动作降级为：logrus 钩子改 SQL 写日志表，账号复用。

**统计错误修正**：此前汇总"StartSession(2)=事务会话"是错的——那 2 处是 web 层 HTTP 会话服务；**Mongo 事务零使用**（连接串无 replicaSet，standalone 本就不支持）。

**确认零使用**：Watch/GridFS/Distinct/RunCommand/索引管理/ReplaceOne/FindOneAndDelete/$or/$and/$exists/$inc/$addToSet/Hint/Collation/Projection。

文档同步：og-通用-JSON与JSONB.md 新增 §六'''（特有用法映射速查表 + 操作符全量清单），§五 补 $unwind 真实用例。

## 决策

- TSL 迁移方案：**jsonb 列 + 整体读整体写 + 乐观锁（row_version）**；按内容查用 `@>`+GIN。被否方案：TEXT 列（无 @>/GIN，jsonb 全覆盖其能力）、拆 3 张子表（TSL 是整体读取，拆表要 3 次 join，违背读模式）。依据见 og-通用-JSON与JSONB.md §六。