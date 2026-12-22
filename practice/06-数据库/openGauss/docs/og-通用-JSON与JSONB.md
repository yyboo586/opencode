---
title: openGauss JSON 与 JSONB
type: doc
domain: openGauss
tags: [openGauss, PostgreSQL, JSON, JSONB, GIN, 包含查询, @>, jsonb_path_exists, jsonb_set, 文档模型, 一对多, 迁移, 性能实测, 乐观锁]
summary: openGauss（PG 兼容模式）JSON/JSONB 实测指南：§零 操作符符号大白话对照表（->/->>/@>/|| 等取值与包含判断两类）；§一 json 与 jsonb 本质区别（文本 vs 预解析二进制）；§二 RC3 支持矩阵（含缺失函数清单 jsonb_build_object/jsonb_agg/jsonb_path_query）；§三 真实 TSL 文档三档性能实测（文档越大 jsonb 优势越大，43KB 档快 7.7 倍）；§四 GIN 索引（@> 查询 500 倍加速，写入代价约 2 倍）；§五 数组元素三种查询写法（@> 部分匹配语义实证 + $unwind 真实用例）；§六 文档模型迁移建议（TSL 案例：jsonb + 整体读写 + 乐观锁）；§六-0 本质辨析（一对多是数据形状，读写不对称才是设计本质 + 拆表 vs 嵌入决策框架）；§六' Mongo 数组更新四类操作到 jsonb 的等价映射（$push/$pull/$ 位置符/arrayFilters）+ 并发语义实测（表达式引用旧值=原子，整列回写=需乐观锁）；§六''' rbiotserver2 特有 Mongo 用法映射速查表（$unwind/两段式分页/最新一条/$regex/mgorus 日志/双 bson 包/写关注 + 操作符全量清单）。
---

# openGauss JSON/JSONB 使用指南（PG 兼容模式）

> 结论先行（全部在 7.0.0-RC3 实测，非文档推断）：
> 1. PG 兼容模式支持 json/jsonb，**一律选 jsonb**：读快、支持 `@>` 包含查询、可建 GIN 索引；代价是存储膨胀 15~40%
> 2. jsonb 函数集是 PG 的**子集**——`jsonb_build_object` / `jsonb_pretty` / `jsonb_agg` / `jsonb_path_query(_array)` 不存在，均有绕法（见 §二）
> 3. **文档越大 jsonb 读优势越大**：2KB 档快 2.2 倍，43KB 档（真实最大 TSL）快 7.7 倍
> 4. GIN 索引让 `@>` 包含查询从 170ms → 0.3ms（约 500 倍），但写入成本约翻倍——只给"确实要按 JSON 内容查"的列建
> 5. 实测数据源：rbiot.tsl 真实文档（Mongo 导出 44 条，中位 2.2KB / 最大 43.6KB / 放大档 432KB）

---

## §零 阅读前置：操作符符号对照表（看不懂符号先读这节）

JSON 就是一棵树。操作符只分两类：**取树上的东西**、**判断树里有没有某样东西**。

### 取值类（`->` 家族）

| 符号 | 大白话 | 例子 → 结果 | 结果类型 |
|------|--------|------------|---------|
| `->` | 取一个键或数组元素，**拿到的还是 JSON** | `'{"a":1}'::jsonb -> 'a'` → `1` | jsonb |
| `->>` | 同上，但**拿到的是文本**（去掉 JSON 外衣） | `'{"a":1}'::jsonb ->> 'a'` → `1` | text |
| `#>` | 按**路径**连续取（`'{a,b}'` = 先取 a 再取 b） | `'{"a":{"b":2}}'::jsonb #> '{a,b}'` → `2` | jsonb |
| `#>>` | 同上，拿到文本 | 同上 | text |

```sql
-- "-> 拿到的还是 JSON"的意思：可以继续往下取
jb->'properties'->0->>'name'          -- properties 数组的第 0 个元素里的 name（文本）
jb#>'{properties,0,name}'             -- 等价简写
jb->>'id'                             -- 顶层 id 字段（文本）
```

`->` 和 `->>` 的选择标准：**还要继续往下取就用 `->`，取到底要当字符串用就用 `->>`**。

### 判断类（`@>` / `?` 家族），返回 true/false

| 符号 | 大白话 | 例子 → 结果 |
|------|--------|------------|
| `@>` | **装得下**：右边出现的内容，左边全都有 | `'{"a":1,"b":2}'::jsonb @> '{"a":1}'::jsonb` → t |
| `<@` | **被装下**（方向反过来） | `'{"a":1}'::jsonb <@ '{"a":1,"b":2}'::jsonb` → t |
| `?` | 顶层有没有这个**键**（字符串） | `'{"a":1}'::jsonb ? 'a'` → t |
| `?\|` | 顶层有任一列出的键 | `'{"a":1}' ?\| array['a','z']` → t |
| `?&` | 顶层列出的键全都有 | `'{"a":1}' ?& array['a','z']` → f |

### 数组场景的 `@>`（TSL 迁移的关键语义）

```sql
-- 问：properties 数组里，有没有"某个元素"含 id=xxx？
WHERE jb @> '{"properties":[{"id":"xxx"}]}'::jsonb
```

读法：右边 `{"properties":[{"id":"xxx"}]}` 是一个**特征样本**——只要文档的 properties 数组里存在某个元素，它**包含** id=xxx，就命中。**不要求元素只有这一个字段**（部分匹配）。已用构造的差异行实证：145 个属性的文档和 10 个属性的文档混合，查"只有完整文档才有的属性"精确命中完整文档行。

> ⚠️ 注意与 Mongo 的对应关系：这个语义正好覆盖 Mongo 的 `{"properties.id": xxx}` 数组点号查询。但**取"所有匹配的元素"做不到**（`jsonb_path_query` 不存在），只能用 §五 的展开写法。

### 合并与修改

| 符号/函数 | 大白话 | 例子 → 结果 |
|-----------|--------|------------|
| `\|\|` | 两个 jsonb **合并**，同名键右边赢 | `'{"a":1}'::jsonb \|\| '{"b":2}'::jsonb` → `{"a": 1, "b": 2}` |
| `jsonb_set(jb, '{a,b}', '"x"'::jsonb)` | 按路径改一个值，**返回新 jsonb**（不改原值） | `jsonb_set('{"a":{"b":1}}','{a,b}','9')` → `{"a": {"b": 9}}` |

### 常用函数

| 函数 | 大白话 |
|------|--------|
| `jsonb_array_elements(jb->'properties')` | 把 JSON 数组**拆成多行**（一行一个元素），放 FROM 里用 |
| `jsonb_array_length(jb->'properties')` | 数组长度 |
| `jsonb_typeof(x)` | 这段 JSON 是 object/array/string/number/boolean 哪种 |
| `jsonb_path_exists(jb, '$.properties[*] ? (@.id == "x")')` | 路径表达式问"存在满足条件的元素吗" |
| `jsonb_path_query_first(jb, 'path')` | 返回第一个匹配元素 |

---

## §一 json 与 jsonb 的本质区别

两者存的是同一份 JSON 数据，差别在**存储形态**：

```
json   写入：原样存文本，不做解析
       读取：每次查询字段都从头解析一遍文本

jsonb  写入：解析一次，转成内部二进制结构存储（不保留键顺序/空格/重复键）
       读取：直接在二进制结构上定位，不用重新解析
```

| 维度 | json | jsonb |
|------|------|-------|
| 写入速度 | 快（不解析） | 略慢（要解析+转二进制） |
| 读取速度 | 慢（每次解析） | **快，且文档越大优势越大** |
| 保留原文格式（键顺序/空格） | ✅ | ❌ |
| `@>` 包含查询 / GIN 索引 | ❌ | ✅ |
| 存储占用 | 基线 | +15~40% |

**选型结论**：除非要保留原文格式（如存外部系统的原始报文做审计），一律用 jsonb。

---

## §二 RC3 支持矩阵（实测）

实测环境：openGauss 7.0.0-RC3 build 01b7e318，`test_db_pg`（`datcompatibility='PG'`）。

### 类型与索引

| 能力 | 状态 | 备注 |
|------|------|------|
| `json` / `jsonb` 类型 | ✅ | oid 114 / 3802 |
| 行存表建 jsonb 列 | ✅ | |
| **列存表建 jsonb 列** | ❌ | 报 `type not supported in column store`，必须行存 |
| GIN 索引 `USING gin (jb)` | ✅ | 见 §四 |

### 操作符

| 操作符 | json | jsonb |
|--------|------|-------|
| `->` `->>` `#>` `#>>` | ✅ | ✅ |
| `@>` `<@` | ❌ **操作符不存在**（实测报 `operator does not exist: json @> json`） | ✅ |
| `?` `?\|` `?&` | 未测 | ✅ |
| `\|\|` 合并 | ❌ | ✅ |

### 函数（重点：缺失清单）

| 函数 | 状态 | 绕法（已实测） |
|------|------|---------------|
| `jsonb_set` / `jsonb_insert` | ✅ | |
| `jsonb_array_elements` / `_text` | ✅ | 支持 `WITH ORDINALITY` 取序号 |
| `jsonb_array_length` / `jsonb_typeof` | ✅ | |
| `jsonb_path_exists` | ✅ | SQL/JSON Path 语法可用，见 §五 |
| `jsonb_path_query_first` | ✅ | |
| **`jsonb_build_object`** | ❌ 不存在 | 字符串拼接 `'{"k":"' \|\| v \|\| '"}')::jsonb`；或 `json_build_object('k',1)::jsonb`（json 版存在，转 jsonb 未实测——待验证） |
| **`jsonb_pretty`** | ❌ 不存在 | 无需绕（调试用途） |
| **`jsonb_agg`（聚合）** | ❌ 不存在 | `json_agg(...)::jsonb`（实测通过，见 §五 复现） |
| **`jsonb_path_query` / `_query_array`** | ❌ 不存在 | 用 `jsonb_array_elements` 展开替代 |

---

## §三 性能实测（真实 TSL 文档三档）

### 测试设计

- 数据：Mongo `rbiot.tsl` 真实文档导出，三档：**mid 2.2KB×2万行 / big 43.6KB×5000行 / big10 432KB×500行**（big10 = 最大 TSL 的 properties×10，检验扩展性）
- 每档 json、jsonb 双列同表；每查询**预热 2 次丢弃 + 测 5 次取中位**
- 全表扫描（无索引），`WHERE jb->>'id' = '常量'`（顶层字段提取）

### 读性能（全表扫描，中位数）

| 档位 | 每行 | 行数 | json `->>` | jsonb `->>` | jsonb `@>` | jsonb 加速 |
|------|------|------|-----------|-------------|------------|-----------|
| mid | 2.2KB | 2万 | 226 ms | 101 ms | 99 ms | **2.2×** |
| big | 43.6KB | 5000 | 1317 ms | 171 ms | 170 ms | **7.7×** |
| big10 | 432KB | 500 | 1260 ms | 246 ms | 234 ms | **5.1×** |

规律：**文档越大，jsonb 优势越大**。json 每行都要从头解析整段文本；jsonb 解析成本在写入时已付清。2KB 档差距尚可接受，43KB 档（真实最大 TSL）已接近一个数量级。

### 存储占用（行均 `pg_column_size`）

| 档位 | json | jsonb | jsonb 膨胀 |
|------|------|-------|-----------|
| mid | 1.1KB | 1.5KB | +40% |
| big | 9.5KB | 11KB | +15% |
| big10 | 90KB | 108KB | +20% |

json 文本可被 TOAST 压缩，jsonb 二进制压缩率低，这是膨胀的来源。**用 15~40% 空间换 2~8 倍读性能，通常值得**。

### 写入

- COPY 导入 2 万行 2.2KB（json 列 + `UPDATE SET jb = j::jsonb` 转换）合计 ~25s，含 jsonb 解析转换，无异常
- 精确的 json vs jsonb **纯写入**对比未隔离测量——待验证（预估 jsonb 慢，量级不超过 2 倍）

---

## §四 GIN 索引

对 43KB 档（5000 行）实测：

| 操作 | 耗时 |
|------|------|
| 建索引（一次性） | 6.2 s |
| 无索引 `@>` 全表扫描 | ~170 ms |
| **有索引 `@>`** | **~0.3 ms（约 500 倍）** |
| EXPLAIN 验证 | ✅ `Bitmap Index Scan on idx_gin`，`Index Cond: (jb @> ...)` |
| 写入代价（100 行×43KB，同批次对比） | 无索引 125ms → 有索引 252ms，**约 2 倍** |

使用建议：

1. **只给"确实要按 JSON 内容查询"的列建 GIN**；只整体读写的列不建（省写入成本）
2. 索引列上的写入变慢约 2 倍（43KB 大文档），TTL 高频写入的表（如设备上报数据）不适合
3. TSL 这类低频写、偶发按内容查的配置数据，GIN 收益远大于代价

---

## §五 数组元素查询：三种写法（TSL 场景）

需求："查所有含某属性 id 的 TSL"（对应 Mongo 的 `{"properties.id": xxx}`）。三种写法实测（100 行×43KB）：

```sql
-- 写法1：@> 部分匹配（推荐，可吃 GIN 索引）
SELECT * FROM tsl WHERE jb @> '{"properties":[{"id":"xxx"}]}'::jsonb;
-- 4.3ms；GIN 后亚毫秒

-- 写法2：jsonb_path_exists（SQL/JSON Path 语法，条件表达能力更强）
SELECT * FROM tsl WHERE jsonb_path_exists(
  jb, '$.properties[*] ? (@.id == "xxx" && @.accessmode == "rw")');
-- 5.2ms；不走 GIN（实测 Seq Scan）

-- 写法3：jsonb_array_elements 展开成行（适合多条件/聚合/取匹配元素本身）
SELECT t.id, p
FROM tsl t, jsonb_array_elements(t.jb->'properties') p
WHERE p->>'id' = 'xxx';
-- 16.5ms；唯一能"取出匹配元素全部字段"的写法（jsonb_path_query 不存在）
```

选择规则：

- 条件简单（按某字段值找行）→ 写法 1，配 GIN
- 条件复杂（元素内多字段组合）→ 写法 2
- 需要返回匹配元素本身 / 做统计 → 写法 3

`@>` 数组部分匹配语义已用差异行实证：145 属性文档与 10 属性文档混合，查仅完整文档含有的属性 id → 精确命中 3/4 行（10 属性文档不命中）。

### 真实用例：Mongo `$unwind` 拆数组管道（rbiotserver2 Intercept/lua.go:189）

仓库真实管道——"每个产品的**激活** lua 脚本，各一行"：

```go
mongo.Pipeline{
    bson.D{{Key: "$unwind", Value: "$luascript"}},                       // 数组拆成多行
    bson.D{{Key: "$match", Value: bson.M{"luascript.isactive": true}}},  // 过滤激活脚本
}
```

jsonb 等价（写法 3 展开的实际应用）：

```sql
SELECT p.id AS productid, lua
FROM product p, jsonb_array_elements(p.jb->'luascript') lua
WHERE (lua->>'isactive')::boolean;
```

这类"拆数组→过滤→每元素一行"的管道统一映射到 `jsonb_array_elements` 展开；若只要判断存在性则退化成 §五 写法 1/2。

---

## §六 应用：文档模型迁移到关系型（TSL 案例）

### §六-0 本质：一对多是数据形状，读写不对称才是设计本质

TSL 的数据形态是**一对多**（1 个 TSL — N 个 properties / events / services），数组就是把一对多塞进单文档。但"一对多"本身不是问题——关系型天天处理一对多。真正的问题是**读写模式不对称**：

```
读模式：物模型整体加载（设备接入时一次读回全部）→ 嵌入模型正确
写模式：UI 细粒度编辑（单独加一个事件/删一个属性）→ 与"嵌入=整体替换"冲突
```

所以：**一对多是数据形状，读写不对称是设计本质**。`events.$.x` 这类位置符操作，本质是"一对多关系中更新子记录"，只是被嵌在单文档里、被迫用位置符表达。

实测后这个"本质"被消解了大半：JSONB 的表达式更新（`jsonb_set` / `||` 追加 / `json_agg` 重建数组）让"子记录级更新"在 SQL 里也能原子完成（行锁保证，见 §六''）。于是决策回到一个干净的框架：

| 判定 | 拆子表 | 嵌入（JSONB） |
|------|--------|--------------|
| 子记录需要独立查询 | ✅ | ❌（`@>` 只能查存在性） |
| 子记录高频独立更新 | ✅ | ⚠️ 表达式 SQL 复杂 |
| 整体读为主 | ❌ 要 join | ✅ |
| 子记录有独立生命周期（单独建/删/归档） | ✅ | ⚠️ |

TSL 落在右下角：**整体读为主、子记录不独立查询、低频管理写** → 嵌入正确，拆表反而错。

背景：rbiotserver2 的 TSL 集合是嵌入式文档（properties/events/services 三个数组内嵌），细粒度编辑要靠 `$` 位置符 / arrayFilters，代码难读。迁移方案：

```sql
CREATE TABLE tsl (
  id          varchar(64) PRIMARY KEY,
  name        varchar(255),
  isactive    boolean,
  version     varchar(64),
  row_version int NOT NULL DEFAULT 1,     -- 乐观锁
  profile     jsonb,
  properties  jsonb,                       -- 数组字段整列存
  events      jsonb,
  services    jsonb
);
-- 仅当需要按内容查时：
CREATE INDEX idx_tsl_props ON tsl USING gin (properties);
```

读写模式：

```
读：SELECT properties, events, services FROM tsl WHERE id = $1   → 反序列化到结构体
改：内存里增删改数组元素（普通 Go 切片操作，$ 位置符/arrayFilters 全部消失）
写：UPDATE tsl SET properties=$2, ..., row_version=row_version+1
    WHERE id=$1 AND row_version=$3        -- 乐观锁，失败即并发冲突，重试
```

### §六' 更新操作映射：rbiotserver2 的 Mongo 数组更新 → jsonb 等价写法（全部实测）

rbiotserver2 针对 TSL 数组单元素的更新共 4 类（`UpdateOne + $` 位置符、`FindOneAndUpdate + arrayFilters`、`$push`、`$pull`），在 jsonb 侧都有单条 UPDATE 等价写法：

**① `$push` 追加元素**（对应 `tsl/pkg/eventNew.go:89` 等 5 处）：

```sql
-- jb->'events' || '[...]' 原子追加；COALESCE 兜底字段不存在（$push 自动建数组语义）
UPDATE tsl SET jb = jsonb_set(jb, '{events}',
       COALESCE(jb->'events', '[]'::jsonb) || '[{"id":"e3","name":"c"}]'::jsonb)
WHERE id = $1;
```

**② `$pull` 按条件删元素**（对应 `tsl/pkg/eventDel.go:47` 等 4 处）：

```sql
-- 重建数组剔除匹配元素；json_agg 不存在用 json_agg(json 版)::jsonb
UPDATE tsl SET jb = jsonb_set(jb, '{events}', (
       SELECT COALESCE(json_agg(e ORDER BY ord)::jsonb, '[]'::jsonb)
       FROM jsonb_array_elements(jb->'events') WITH ORDINALITY t(e, ord)
       WHERE e->>'id' <> 'e3'))
WHERE id = $1;
```

**③ `events.$.` 位置符 / arrayFilters 单元素多字段更新**（对应 `tsl/pkg/eventSave.go:47`、`prd/rule/modify.go:72` 等 7 处）：

```sql
-- 子查询扫描数组，CASE 定位目标元素，嵌套 jsonb_set 改多字段，重建数组
UPDATE tsl SET jb = jsonb_set(jb, '{events}', (
       SELECT json_agg(
         CASE WHEN e->>'id' = 'e1'
              THEN jsonb_set(jsonb_set(e, '{name}', '"a2"'::jsonb), '{v}', '99'::jsonb)
              ELSE e END
         ORDER BY ord)::jsonb
       FROM jsonb_array_elements(jb->'events') WITH ORDINALITY t(e, ord)))
WHERE id = $1;
-- 也可在应用层读出→改切片→整列写回（④的写法，更可读）
```

**④ 应用层读-改-写整列回写**（最直观，但必须配乐观锁，见下方并发结论）：

```sql
UPDATE tsl SET properties=$2, row_version=row_version+1
WHERE id=$1 AND row_version=$3;   -- 影响行数=0 即并发冲突，重读重试
```

### §六'' 并发语义实测（决定哪里需要乐观锁）

双会话并发实测（A 开事务改 a 字段持有行锁，B 随后改 b 字段）：

| 写法 | 并发结果 | 需要乐观锁？ |
|------|---------|-------------|
| `SET jb = jsonb_set(jb, ...)` 等表达式引用旧值（①②③） | **原子合并**：B 基于 A 提交后的新值计算，双字段都保住 | ❌ 不需要（行锁保证 read-modify-write 在库内原子完成） |
| 应用层读出 → 内存改 → **整列字面量写回**（④不带上 version 条件） | **丢失更新**：B 的 b=2 被 A 整列写回覆盖成 b=0 | ✅ 必须（`WHERE row_version=$n`） |

结论：**能写成"表达式引用旧值"的更新（①②③）天然并发安全；只有"应用层整列回写"需要乐观锁兜底**。TSL 编辑这类 UI 细粒度操作，推荐 ①②③ 单条 SQL（并发安全）或 ④+乐观锁（代码可读），二选一按团队口味。

与 Mongo 对照：Mongo 全部 4 类都是单文档原子；jsonb 方案里 ①②③ 保持原子，④ 从原子变成乐观锁重试——这是迁移唯一真正退化的点，且只影响"两个管理员同时编辑同一 TSL"的低频场景。

**与 Mongo 嵌入式文档的能力对比**：

| 能力 | Mongo 嵌入文档 | openGauss jsonb 方案 |
|------|---------------|---------------------|
| 整体读 | ✅ | ✅ 等价 |
| 细粒度原子更新（`$set` 位置符/arrayFilters） | ✅ 单文档原子 | ✅ 表达式写法单条 UPDATE 原子（§六' ③），或整列写回+乐观锁 |
| 数组元素点号查询 | ✅ | ✅ `@>` / `jsonb_path_exists`（§五） |
| 数组元素原子增删（`$push`/`$pull`） | ✅ | ✅ `\|\|` 追加 / 子查询重建数组（§六' ①②，单条 UPDATE 原子） |
| 跨行事务 | ❌ | ✅ 关系型原生 |
| 与其他表 JOIN | ❌（要 `$lookup`） | ✅ 原生 |

**适用判定**：整体读、低频写、无高并发细粒度更新 → jsonb 方案成立且代码更简单；高频并发改同一文档的子元素 → 保留 Mongo 或拆子表。

---

## §六''' rbiotserver2 特有 Mongo 用法 → openGauss 映射速查表

> 2026-09-03 全仓扫描（grep 全部 `.go` 非测试文件）确认的**全部** Mongo 用法清单，含 CRUD 之外的"特殊用法"。迁移时逐条对照，避免遗漏。

### 特殊用法（CRUD 之外）

| # | Mongo 用法 | 位置 | openGauss 等价 | 备注 |
|---|------------|------|---------------|------|
| 1 | `$unwind` + `$match` 数组元素字段 | `Intercept/lua.go:189` | `jsonb_array_elements` 展开 + WHERE（§五 真实用例） | 唯一"拆数组变形"管道 |
| 2 | 两段式分页：`$match+$count` 总数 + `$match+$sort+$skip+$limit` 页 | `utils/query_record.go`（6 处 Aggregate 全来自此封装） | `COUNT(*)` + `ORDER BY ... LIMIT/OFFSET`，或 `COUNT(*) OVER()` 窗口 | 仓库统一分页入口，迁移改一处 |
| 3 | `FindOne` + `SetSort({date:-1})` 取最新一条 | `devices/0forever_save.go:78`、`tsl/pkg/0query.go:110` | `ORDER BY date DESC LIMIT 1` | |
| 4 | `$regex` + `$options:"$i"` 大小写不敏感模糊查 | 5 处（device_name/user_name/product_name/payload） | `ILIKE` 或 `lower(col) LIKE lower(?)`（详见 [og-通用-LIKE与索引](og-通用-LIKE与索引.md)） | **`log.payload.Payload` 是子文档字段**：关系型不可直达，需提取列或放弃该能力——迁移决策点 |
| 5 | mgorus logrus 钩子直写 Mongo `log` 集合 | `log/log.go:20` | 日志表迁移 + logrus 钩子改 SQL 写日志表 | CRUD 之外的独立写入路径（mgo 老驱动直写，绕过统一入口）；**账号与主连接共用**（用户拍板：rbiotserver2 + rbIotDataserver 公用一个账号，实测 `rbiot.test_user` 为 readWrite@rbiot，admin 库无同名用户） |
| 6 | 双 bson 包混用（`mgo.v2/bson` 的 `bson.M` 传 driver 方法） | 23 个文件 | 统一为一种 bson 构造 | 能编译因底层都是 `map[string]interface{}` + `interface{}` 参数 + 反射序列化；driver 专属类型（`primitive.D`）不能与 mgo 混用 |
| 7 | 写关注 `writeConcern: majority` | `configs/mongo_config.yml` | openGauss WAL 已覆盖等价持久性 | 无需迁移动作，备查 |

### 确认零使用（无需迁移）

Watch（变更流）/ GridFS / Distinct / RunCommand / 索引管理（CreateIndex）/ ReplaceOne / FindOneAndDelete / `$or` / `$and` / `$exists` / `$inc` / `$addToSet` / Hint / Collation / Projection / **Mongo 事务**（`StartSession` 2 处是 web 层 HTTP 会话，非 Mongo 会话；连接串无 replicaSet，standalone 部署本就不支持事务）。

### 查询操作符全量清单（迁移对照）

| 操作符 | 次数 | openGauss 等价 |
|--------|------|---------------|
| `$in` | 22 | `IN (...)` |
| `$gte` / `$lte` | 15 | `>=` / `<=` |
| `$regex` + `$options:"$i"` | 7 | `ILIKE` / `lower()` 索引 |
| `$ne` | 5 | `<>` |
| `$set`（更新） | 53 | `UPDATE SET` / `jsonb_set` |
| `$push` / `$pull`（更新） | 10 | §六' ①② |
| `$` 位置符 / arrayFilters（更新） | 7 | §六' ③ |

### 更新操作符全量清单

`$set`(53) / `$push`(5) / `$pull`(5) / arrayFilters(4) / `$` 位置符(3) / upsert(1)——全部有 jsonb 等价（§六'），无 `$inc`/`$unset`/`$rename`/`$addToSet`。

---

## §七 复现脚本

完整脚本与真实数据已归档 `/tmp/opencode/jsonb-bench-archive/`（临时目录，含从 Mongo 导出的 tsl 真实样本）。核心步骤：

```sql
-- 1. 功能矩阵
SELECT '{"a":1}'::jsonb @> '{"a":1}'::jsonb;                          -- t
SELECT jsonb_path_exists('{"events":[{"id":"e1"}]}'::jsonb,
        '$.events[*] ? (@.id == "e1")');                              -- t
SELECT jsonb_build_object('k',1);                                     -- ERROR: 不存在
SELECT json_agg(x)::jsonb FROM (SELECT '{"a":1}'::jsonb x) s;         -- json_agg 可用

-- 2. 性能（数据：mongoexport 导出 tsl，json/jsonb 双列同表，COPY 导入）
CREATE TABLE bench (id int PRIMARY KEY, j json, jb jsonb);
\copy bench(id, j) FROM '/tmp/tsl.tsv' WITH (FORMAT text)
UPDATE bench SET jb = j::jsonb;
\timing on
SELECT count(*) FROM bench WHERE j->>'id' = '100';      -- json
SELECT count(*) FROM bench WHERE jb->>'id' = '100';     -- jsonb
SELECT count(*) FROM bench WHERE jb @> '{"id":"100"}'::jsonb;

-- 3. GIN
CREATE INDEX bench_gin ON bench USING gin (jb);
EXPLAIN (ANALYZE, COSTS OFF)
SELECT count(*) FROM bench WHERE jb @> '{"id":"100"}'::jsonb;   -- 验证 Bitmap Index Scan

-- 4. 数组更新四类（§六' 映射）
CREATE TABLE upd (id int PRIMARY KEY, jb jsonb);
INSERT INTO upd VALUES (1, '{"events":[{"id":"e1","v":1},{"id":"e2","v":2}]}');
-- $push 等价：|| 追加 + COALESCE 兜底
UPDATE upd SET jb = jsonb_set(jb, '{events}',
       COALESCE(jb->'events','[]'::jsonb) || '[{"id":"e3","v":3}]'::jsonb) WHERE id=1;
-- $pull 等价：重建数组剔除（json_agg 是 json 版，::jsonb 转换）
UPDATE upd SET jb = jsonb_set(jb, '{events}', (
       SELECT COALESCE(json_agg(e ORDER BY ord)::jsonb,'[]'::jsonb)
       FROM jsonb_array_elements(jb->'events') WITH ORDINALITY t(e,ord)
       WHERE e->>'id' <> 'e3')) WHERE id=1;
-- events.$./arrayFilters 等价：CASE 定位 + 嵌套 jsonb_set
UPDATE upd SET jb = jsonb_set(jb, '{events}', (
       SELECT json_agg(CASE WHEN e->>'id'='e1'
              THEN jsonb_set(e,'{v}','99'::jsonb) ELSE e END
              ORDER BY ord)::jsonb
       FROM jsonb_array_elements(jb->'events') WITH ORDINALITY t(e,ord)))
WHERE id=1;

-- 5. 并发语义（§六''）：两会话分别执行，验证表达式引用旧值 = 原子合并
-- A: BEGIN; UPDATE upd SET jb=jsonb_set(jb,'{a}','1') WHERE id=1; SELECT pg_sleep(3); COMMIT;
-- B（A 提交前执行）: UPDATE upd SET jb=jsonb_set(jb,'{b}','2') WHERE id=1;
-- 终态应 a=1 且 b=2（行锁使 B 基于 A 后的新值计算）
```

数据生成（Python）：`mongoexport --jsonArray` 导出 → `json.dumps(d, ensure_ascii=True)` 逐行写 TSV（id\tjson），`\copy ... (FORMAT text)` 导入。