## MySQL 锁与 `SELECT ... FOR UPDATE` 学习笔记

> 侧重 InnoDB + 事务隔离级别为 Repeatable Read（MySQL 默认），整理本次对话中提到的几个关键点：快照读、锁定读、默认写锁、以及为什么需要 `SELECT ... FOR UPDATE`。

---

### 1. 快照读 vs 锁定读

- **快照读（Snapshot Read）**  
  - 典型语句：普通 `SELECT ...`（不带 `FOR UPDATE` / `FOR SHARE`）。  
  - 特点：不加行锁，依赖 **MVCC** 从 undo log 中读**历史版本**来构造一致性视图。  
  - 在 RR 下：读事务开始时的一致性视图；在 RC 下：每次语句重新生成视图。  
  - 结论：即使目标行被其他事务 `SELECT ... FOR UPDATE` 锁住，**快照读通常仍然可以读到旧版本，不会被阻塞**。

- **锁定读（Locking Read）**  
  - 典型语句：`SELECT ... FOR UPDATE`、`SELECT ... LOCK IN SHARE MODE / FOR SHARE`。  
  - 特点：读当前最新已提交版本，并对匹配到的记录/范围加行锁（记录锁 / gap 锁 / next-key 锁）。  
  - 结论：其他事务若对同一行做锁定读或写（`UPDATE` / `DELETE` / `INSERT`），会被这些锁阻塞，直到锁释放。

---

### 2. 默认写操作加的是什么锁？

以 InnoDB、RR 隔离级别为前提：

- **UPDATE / DELETE**
  - 对命中的记录加 **行级排他锁（X Lock on Record）**。
  - 在 RR 下通常形成 **next-key 锁**：记录锁 + 间隙锁，用于防止幻读。  
  - 范围更新（`WHERE id BETWEEN ...`）会在对应索引范围内加 next-key 锁，既锁住已存在行，也锁住“间隙”以阻止新的插入。

- **INSERT**
  - 对新插入的记录加 **行级排他锁（X Lock）**。  
  - 还有一种内部使用的 **插入意向锁（Insert Intention Lock）**，协助多个事务同时向同一间隙插入时排队。  
  - 一般不会像 UPDATE/DELETE 那样加 gap 锁（除非遇到唯一键冲突等特殊情况）。

- **表级意向锁**
  - 所有行级 X 锁之前，都会先在表上加 **意向排他锁（IX Lock）**，只是个“我下面某些行被 X 锁住了”的标记，性能开销很小。

> 一句话记忆：  
> **写操作（`INSERT/UPDATE/DELETE`）= 行级 X 锁 + 表级 IX 锁；在 RR 下，UPDATE/DELETE 多表现为 next-key 锁（防幻读）。**

---

### 3. 为什么还需要 `SELECT ... FOR UPDATE`？

问题本质：**仅靠 `UPDATE` 自己加的锁，只保护“更新那一下”的瞬间，保护不了“更新前那一段业务逻辑”。**

典型业务流程（扣库存 / 改余额）：

1. 先 `SELECT` 当前值；
2. 在应用里判断：是否足够？是否允许？；
3. 符合条件再 `UPDATE` 扣减；

如果第 1 步是普通 `SELECT`（快照读，不加行锁），在高并发下可能出现：

- T1 在步骤 1 读到 `stock = 15`；  
- T2 也在步骤 1 读到 `stock = 15`；  
- 两边都认为“够 10”，都执行 UPDATE；  
- 最终可能多扣、甚至出现负库存。

改用：

```sql
BEGIN;
SELECT stock FROM product WHERE id = 1 FOR UPDATE;
-- 在同一事务内做业务判断与后续 UPDATE
COMMIT;
```

- `SELECT ... FOR UPDATE`：
  - 读取当前最新值；
  - 对这行加排他锁（X / next-key 锁）；  
  - 直到事务提交/回滚前，其他事务对该行的 UPDATE/DELETE/`SELECT ... FOR UPDATE` 都会被阻塞。

> 核心作用：  
> **把“读 + 业务判断 + 最终写”这一整个过程放进同一个事务里，并用行锁把涉及到的行锁住，避免并发条件竞争与超卖/余额错乱。**

---

### 4. `UPDATE` 一句能不能搞定？什么时候必须用 `SELECT ... FOR UPDATE`？

- 有些场景可以直接用一条带条件的 UPDATE，例如扣库存：

```sql
UPDATE product
SET    stock = stock - 10
WHERE  id = 1 AND stock >= 10;
-- 受影响行数为 1 → 扣减成功；为 0 → 库存不足或记录不存在
```

- 这种写法天然避免“并发多扣”，而且性能更好，是推荐的**乐观 + 条件更新**方式。

- 但在很多真实业务里：
  - 逻辑复杂，需要多次读写、多表联动；
  - 需要先读旧值，做一堆校验、计算，再决定如何更新；
  - 无法用一条 UPDATE 表达完整逻辑。

> 这时就适合使用 `SELECT ... FOR UPDATE`：  
> **先锁定需要参与决策的那几行，然后在同一事务里完成所有“读→判断→写”，确保整个过程对并发事务是串行化的。**

---

### 5. 小结与实践建议

- **快照读**（普通 SELECT）：
  - 不加行锁，依赖 MVCC，适合“读多写少”“允许短暂不一致”的场景。  
- **锁定读**（`SELECT ... FOR UPDATE` / `FOR SHARE`）：
  - 读当前最新值并加锁，适合“读完要基于此结果做决策并更新”的强一致场景。  
- **写操作（INSERT/UPDATE/DELETE）**：
  - 默认都是行级 X 锁 + 意向锁，RR 下 UPDATE/DELETE 一般是 next-key 锁。  
- 设计更新逻辑的经验法则：
  - 能用一条 UPDATE 带条件解决的，优先用“条件 UPDATE + 检查影响行数”；  
  - 不行时，再用事务 + `SELECT ... FOR UPDATE` 把“读 + 业务逻辑 + 写”捆在一起。

