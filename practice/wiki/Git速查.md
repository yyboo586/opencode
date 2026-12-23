---
title: Git 速查手册
type: reference
domain: Git
tags: [Git, reset, config, redoc, OpenAPI, CRLF, LF, gitattributes, editorconfig, clone, SSH, 代理, FlClash]
summary: Git 常用操作命令速查：重置提交、配置管理、换行符规范化（CRLF/LF）、API 文档构建（redoc-cli）、clone 慢（SSH 不走代理）排查。
---

# Git 速查手册

> Git 常用操作命令。

---

## 一、常用命令

### 代码提交

```bash
# 软重置：保留修改，撤销 commit
git reset --soft <commitHash>

# 硬重置：丢弃修改，回到指定状态
git reset --hard <commitHash>

# 修改最近一次提交的作者信息
git commit --amend --author="新作者 <email@example.com>"
git commit --amend --reset-author
git commit --amend --no-edit --date "$(date)"
```

### 配置管理

```bash
# 查看当前配置
git config --list

# 全局配置
git config --global user.name "姓名"
git config --global user.email "邮箱"

# 当前仓库配置
git config user.name "项目专用姓名"
git config user.email "项目专用邮箱"
```

---

## 二、完整配置

```conf
[user]
    name = yyboo
    email = yyboo@qq.com
[alias]
    st = status
    co = checkout
    ci = commit
    br = branch
[color] 
    ui = true
    diff = true
    status = true
    branch = true
    interactive = true
[log]
    decorate = true # git log 时显示引用的分支信息
[credential]
    helper = store
[core]
    quotepath = false # 解决中文文件名乱码
    autocrlf = false # 禁用自动转换，换行统一交给 .gitattributes
```

---

## 三、换行符规范化（CRLF / LF）

### 现象

- Windows 编辑器保存的文本文件带 `\r\n`，`git diff` 显示整个文件每一行都被改写
- Go 文件被 `gofmt -l .` 全部列为未格式化，`gofmt -w` 后整文件 diff

### 成因

| 环节 | 行为 |
|------|------|
| Windows 编辑器 | 新建/保存默认写入 CRLF |
| `core.autocrlf=false` | git 不做换行转换，按工作区原样入库 |
| 仓库无 `.gitattributes` | 没有仓库级规则，CRLF 被原样提交 |

三者叠加，CRLF 就会固化进索引和提交对象。

### 排查

```bash
# i=索引，w=工作区；出现 crlf 即为异常
git ls-files --eol

# 只看异常文件
git ls-files --eol | grep -i crlf

# 查看换行转换配置
git config --show-origin --get core.autocrlf
```

### 仓库配置

`.gitattributes`：文本文件统一 LF，Windows 脚本保留 CRLF。

```gitattributes
* text=auto eol=lf
*.bat text eol=crlf
*.cmd text eol=crlf
*.ps1 text eol=crlf
```

`.editorconfig`：编辑器新建文件默认 LF。

```ini
root = true

[*]
charset = utf-8
end_of_line = lf
insert_final_newline = true

[*.{bat,cmd,ps1}]
end_of_line = crlf
```

### 存量清洗

```bash
# 1. 按 .gitattributes 重新规范化索引（不改磁盘文件）
git add --renormalize .

# 2. 刷新工作区，让磁盘文件也变成 LF
#    checkout-index 可能因 stat 命中而跳过，对残留文件逐个移走后重新检出
mkdir -p /tmp/crlf-backup
git ls-files --eol | awk -F'\t' '$1 ~ /w\/crlf/ {print $2}' |
while IFS= read -r f; do
    mkdir -p "/tmp/crlf-backup/$(dirname "$f")"
    mv -- "$f" "/tmp/crlf-backup/$f"
    git checkout -- "$f"
done

# 3. 确认索引和工作区都没有残留
git ls-files --eol | grep -i crlf

# 4. 单独提交纯换行变更
git commit -m "chore: 统一换行符为 LF"
```

注意：

- `git add --renormalize .` 只更新索引，不修改磁盘文件
- `core.autocrlf` 是本地配置，换机器后可能不同；`.gitattributes` 跟随仓库且优先级更高
- `.bat` / `.cmd` / `.ps1` 保留 CRLF，避免 Windows 脚本解析问题

---

## 四、API 文档构建

```bash
# 安装 redoc-cli
sudo npm install -g redoc-cli

# 从 OpenAPI 规范生成静态文档
redoc-cli bundle openapi.json -o docs/index.html
```

---

## 五、clone 很慢（SSH 不走代理）

### 现象

FlClash 正常运行，但 `git clone git@github.com:...` 只有几十 KiB/s（`~/.ssh/config` 不存在时直连 22 端口）。

### 成因

`http_proxy` / `https_proxy` 只对 HTTP/HTTPS 传输和读取这些变量的客户端生效。`git@github.com:` 走 SSH 传输，`ssh` 客户端不读代理环境变量，直连 22 端口；`~/.ssh/config` 未配 `ProxyCommand` 时代理形同虚设。已实测：只设了 `http_proxy` / `https_proxy`（无 `all_proxy`）、无 `~/.ssh/config` 时，clone 流量完全绕过 FlClash。

### 排查

```bash
env | grep -i -E 'proxy|all_proxy'
cat ~/.ssh/config 2>/dev/null
```

### 解决（按省事程度排序）

**1. 改用 HTTPS 地址**（git/curl 读取 `https_proxy`，自然走代理）：

```bash
timeout 600 git clone https://github.com/alibaba/nacos.git
```

不改命令的临时写法（`url.<base>.insteadOf` 把 SSH 地址改写成 HTTPS）：

```bash
timeout 600 git -c url."https://github.com/".insteadOf="git@github.com:" clone git@github.com:alibaba/nacos.git
```

**2. 让 SSH 也走代理**，`~/.ssh/config` 加：

```
Host github.com
  Hostname ssh.github.com
  Port 443
  User git
  ProxyCommand nc -X connect -x 192.168.0.208:7890 %h %p
```

`nc` 需为支持 `-X connect` 的 OpenBSD 版，或换 `ncat --proxy 192.168.0.208:7890 --proxy-type http %h %p`；`ssh.github.com:443` 同时绕开 22 端口被封的情况。代理地址按本机实际环境替换（示例为 FlClash LAN IP:7890）。

**3. FlClash 开 TUN 模式**：在网络层接管全部 TCP（含 SSH），需管理员权限且 WSL 流量要能被 Windows 侧 TUN 正确路由，配置最麻烦。

验证代理本身可用：

```bash
timeout 10 curl -x http://192.168.0.208:7890 -I https://github.com
```

注意：

- 已开始的 clone 先 `Ctrl+C` 中断再重来。
- 代理分流规则只管「已进入 FlClash 的流量」，这里解决的是「流量根本没进 FlClash」。代理绕过配置见 [代理绕过配置.md](代理绕过配置.md)。