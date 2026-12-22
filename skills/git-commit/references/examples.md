# git-commit — 展示与确认示例

> 主文件 `../SKILL.md` Step 5 定义展示与确认协议；本文件只放示例。

## 单一改动示例

```text
本次变更：
  src/auth/login.go   (新增 45 行)

候选 commit message:
  feat(auth): 新增登录接口

确认？[y/e/r/n] (y=yes, e=edit, r=retry, n=abort):
```

## 混合 commit 示例

```text
本次变更：
  storage/storage.go                            (+12 -3, 修复 Seek 错误处理)
  forward/forward.go, worker/writestoragejob.go (加 ctx 超时)
  storage/helper_test.go, storage_test.go       (requireDB 取代 skipIfShortOrNoDB)
  Makefile, build.sh, .golangci.yml             (构建链升级)
  skills/example-build-test/SKILL.md            (新增 skill)
  changes/archive/...                           (归档 2 个 change)

候选 commit message:
  refactor(storage): openGauss 迁移治理收尾

  - fix(storage): position 文件 Seek 错误显式处理，避免幽灵推进
  - refactor(forward/worker): storage 读写加 5s/10s ctx 超时兜底
  - build: Makefile 精简 + build.sh 默认 arm64 + 接入 golangci-lint
  - docs: 新增 example-build-test skill + 归档 2 个 change

确认？[y/e/r/n] (y=yes, e=edit, r=retry, n=abort):
```

（上例中 storage 测试改动是 fix(storage) 的配套验证，不单列 test facet——按 `message-format.md` facet 判定规则归并）
