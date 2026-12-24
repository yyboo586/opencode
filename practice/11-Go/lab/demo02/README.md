# 依赖关系的变化意味着什么

> 对应练习：`demo02`（接口与依赖倒置）
>
> 本文回答一个问题：把接口从基础设施层挪到业务层、让依赖箭头反过来，到底改变了什么？

## 1. 先看三种写法

### 写法 A：业务直接依赖具体实现

```go
// package service（业务层）
import "demo/mysql"

type OrderService struct {
    repo *mysql.MySQLOrderRepo
    sms  *sms.AliyunSMS
}
```

```mermaid
flowchart LR
    Biz["业务 service"] -->|import| Infra["mysql / sms 包<br/>具体实现"]
```

问题：

- 业务包编译时必须带上具体基础设施包；
- 测试不能替换成 fake，必须想办法准备 MySQL / 短信环境；
- 换数据库或短信供应商要改业务代码；
- 如果基础设施实现需要引用业务的 `Order`，很容易形成 import cycle。

### 写法 B：接口定义在基础设施包

```go
// package mysql（基础设施层）
type OrderRepo interface {
    FindByID(id string) (Order, error)
    Save(o Order) error
}

// package service（业务层）
import "demo/mysql"

type OrderService struct {
    repo mysql.OrderRepo
}
```

```mermaid
flowchart LR
    Biz["业务 service"] -->|import| Infra["mysql 包<br/>接口 + 具体实现"]
```

注意：`OrderService` 虽然持有的是接口，但仍然 `import "demo/mysql"` 才能引用这个接口类型。

所以：

- **源码依赖方向没有变**，还是业务依赖基础设施；
- 基础设施仍然决定接口长什么样，容易把 `Ping`、`BeginTx`、`Close` 等业务不需要的方法塞进来；
- 测试替身仍要跟着基础设施的接口走；
- 换基础设施包时，业务的 import 和依赖仍然受影响。

### 写法 C：接口定义在业务包（依赖倒置）

```go
// package service（业务层）
type OrderRepo interface {
    FindByID(id string) (Order, error)
    Save(o Order) error
}

type SMSService interface {
    SendPaidNotice(phone, orderID string) error
}

type OrderService struct {
    repo OrderRepo
    sms  SMSService
}
```

```go
// package mysql（基础设施层）
import "demo/service"

type MySQLOrderRepo struct{ /* ... */ }

func (r *MySQLOrderRepo) FindByID(id string) (service.Order, error) { /* ... */ }
func (r *MySQLOrderRepo) Save(o service.Order) error                { /* ... */ }
```

```mermaid
flowchart LR
    Infra["基础设施 mysql / sms<br/>实现业务定义的接口"] -->|import 业务包| Biz["业务 service<br/>定义 OrderRepo / SMSService"]
    Main["main 组合根"] -->|创建并注入| Biz
    Main -->|创建具体实现| Infra
```

业务包不再 import 基础设施包，接口契约由使用方定义，基础设施方反过来满足这个契约。

## 2. “依赖关系变化”具体意味着什么

### 2.1 谁 import 谁（源码依赖方向）

依赖倒置不会消除运行时的依赖，但会改变**编译期的 import 方向**：

- 改造前：`业务 → 基础设施`；
- 改造后：`基础设施 → 业务`（或 `基础设施 → 领域层`）；
- `main` 是唯一同时认识具体实现和业务服务的地方，负责装配。

这个方向也直接决定 Go 的包依赖图：业务不再被数据库驱动、SDK、配置加载等基础设施依赖拖进来，也更不容易形成 import cycle。

### 2.2 谁拥有契约

接口放在哪一层，决定了“谁说了算”：

- 接口在基础设施层：基础设施按自己能力定义方法，业务适应基础设施；
- 接口在业务层：业务按自己真正需要的能力定义方法，基础设施适配业务。

接口不只是“一个抽象”，它同时定义了**业务对基础设施的承诺和需求边界**。

### 2.3 变化往哪传播

- 业务规则变化 → 业务调整自己定义的接口/实现，再推动适配器跟进；
- 基础设施变化（换 MySQL、换短信商、改 SDK）→ 只改适配器实现和 `main` 装配，业务不用懂细节。

注意：如果只是“接口定义在基础设施包、但接口保持稳定”，换具体实现时业务也许不一定要改逻辑，但业务仍然依赖基础设施包的契约、import 路径和接口形状；这是耦合和责任归属的问题。

### 2.4 测试和替换成本

业务定义小接口后，测试里可以直接写 fake：

- `fakeOrderRepo` 只需要实现 `FindByID`、`Save`；
- `fakeSMS` 只需要实现 `SendPaidNotice`；
- 不用启动 MySQL，不用调用真实短信 API，也不需要实现基础设施接口里用不到的方法。

依赖倒置不是“运行时不需要具体实现”，而是**业务只认识自己需要的接口，具体谁来实现由 `main` 注入**。

### 2.5 两个容易混淆的点

**① 依赖倒置（DIP）和接口隔离（ISP）是两件事**

| | 看什么 | 解决什么 |
|---|---|---|
| 接口隔离 ISP | 接口窄不窄、怎么拆 | 使用方和 fake 不被逼实现无关方法 |
| 依赖倒置 DIP | 接口归谁、业务包 import 谁 | 业务不依赖基础设施包，接口由业务定义 |

判断 DIP 只看一个问题：**业务包有没有 import 基础设施包？**

比如 `storage` 包拆出 `OrderReader`、`OrderWriter` 两个小接口，接口隔离做到了；但业务代码仍写 `import "demo/storage"` 来引用 `storage.OrderReader`，那业务还是依赖基础设施包，DIP 没做到。

**② 一个具体实现可以同时满足多个小接口**

假设业务 A、业务 B 都依赖存储能力，但需要不同：

```go
// 业务 A 只需要读
type OrderReader interface {
    FindByID(id string) (Order, error)
}

// 业务 B 只需要写
type OrderWriter interface {
    Save(o Order) error
}
```

基础设施只需要一个具体类型：

```go
type DBStore struct{ /* ... */ }

func (s *DBStore) FindByID(id string) (Order, error) { /* ... */ }
func (s *DBStore) Save(o Order) error                { /* ... */ }
```

Go 接口是隐式满足的，`*DBStore` 同时满足 `OrderReader` 和 `OrderWriter`，`main` 把同一个实例注入给 A 和 B 即可；A 的 fake 只实现 `FindByID`，B 的 fake 只实现 `Save`。

如果反过来由基础设施包定义一个 `DBOrder` 大接口，通常会包含 A、B 的所有方法，A 的假实现和测试也会被迫实现无关方法。

## 3. 与本 lab 的对应关系

`interfaces.go` 里已经在使用方一侧定义了：

- `DBOrder`：只包含业务真正用到的 `FindByID`、`Save`；
- `SMSService`：只包含业务用到的 `SendPaidNotice`；
- `OrderService`：持有接口而不是具体实现。

后续接入基础设施时，方向应该是：

```text
MySQLOrderRepo / AliyunSMS  ---import---> 业务层的接口与 Order
              ↑
             main 负责创建并注入
```

当前练习为了简单都放在 `package main` 同一个包里，所以暂时看不到真实的包 import 箭头；但设计思路上要把“业务契约”和“基础设施实现”分开。真正拆成多个包后，可以直接用 `go list` 或 import 关系检查这个方向是否成立。

## 4. 自检清单

- [ ] 业务包有没有 import 数据库/短信/具体基础设施包？
- [ ] 接口是否由使用方定义，是否只包含业务实际使用的方法？
- [ ] 单元测试能否不用数据库和短信服务，只用 fake 就验证 `Pay`？
- [ ] 换一种基础设施实现时，是否只需要改适配器和 `main`？
- [ ] 是否清楚运行时调用仍然会经过接口落到具体实现？
- [ ] 有没有为了“用接口”而给每个依赖都造接口？接口应有真实的测试或替换需求。

## 5. 一句话记忆

> **依赖倒置不是消除依赖，而是：业务定义“我需要什么”，基础设施来实现“我能满足它”；编译时箭头指向业务，运行时由 `main` 把具体实现注入进去。**
