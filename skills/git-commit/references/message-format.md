# git-commit — 提交信息格式细则

> 主文件 `../SKILL.md` 保留流程闸门与最小规则；本文件补充 type 枚举、scope 推断与 facet 判定细则。

## type 枚举

| type | 含义 | 例子 |
|------|------|------|
| `feat` | 新功能 | 新增登录接口 |
| `fix` | 修复 Bug | 修复配置加载失败问题 |
| `docs` | 文档变更 | 更新部署说明 |
| `refactor` | 重构（非新功能非修复） | 删除冗余索引文件 |
| `perf` | 性能优化 | 优化管道读写路径 |
| `test` | 添加或修改测试 | 补齐接口类型测试 |
| `build` | 构建系统或依赖变更 | 升级 Go 版本到 1.21 |
| `ci` | CI 配置变更 | 调整 GitHub Actions |
| `chore` | 其他不修改 src/test 的变更 | 更新 AGENTS.md 规则 |
| `revert` | 回退提交 | revert 上次错误提交 |

## scope 推断

按改动主体推断 scope：优先取主改动所属的包/模块名（按 diff 主体与对外行为归属判断）；只有**无单一主模块且跨 3+ 个顶级目录**时才归 `chore`，不机械按目录数量或文件数归 `chore`。同一特性跨 config/data/代码/文档时，facet 仍按对外行为合并，不按顶层目录拆条；scope 取主模块。根据实际 diff 自行判断，不硬编码路径映射表。

## facet 判定（按对外可独立理解的改动单元，不按代码分层）

- facet = 用户/调用方能感知的行为变化（新增一个接口、修一个 bug、删一个索引），**不是**该行为的分层实现（biz/data/service 各层函数、测试、生成代码、配套文档都是同一 facet 的组成部分，不单独列）
- facet 描述 = **对外行为本身**，不附实现元信息——分层归属、测试形态、文档同步、代码分布（"实现横跨 X/Y/Z"、"含单测"、"spec 已同步"）一律不写，这些从 Git diff 与仓库记录可查
- 同一接口跨多层落地 = **1 个 feat**，不拆成 api/biz/data/service 多条；层内实现细节不进 commit message（Git diff 可查，message 只说清对外行为）
- 只有**能脱离其他 facet 独立存在**的改动才单列：独立修复的 bug、独立的性能/构建变更、独立的功能
- 反例：新增一个 REST 接口拆出 feat(api)/feat(biz)/feat(data)/feat(service) 四条——假分层真重复，正确写法是 1 条 feat 说清接口行为
- 反例：同一功能改 `api/` + `config/` + `data/` 拆成 `feat(api)` / `feat(config)` / `feat(data)` 三条——按顶层目录拆分；正确是 1 条 `feat(<主模块>)` 说清对外行为
