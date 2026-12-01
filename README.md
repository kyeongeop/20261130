# 日志脱敏处理服务 — 操作审计

基于 **Go 1.24** 标准库（`bufio`、`encoding/json`、`os` 等，无第三方依赖）实现的日志脱敏与作业审计工具。每次脱敏作业都会生成一条审计记录，让合规团队能回答“谁、在何时、用哪版规则处理了哪份日志”。

## 审计记录包含的内容

每条记录以 JSON Lines 追加写入 `audit.log`，字段如下：

- `job_id` / `timestamp`：作业标识与 UTC 处理时间（RFC3339）。
- `operator`：操作人（CLI 传入，默认取 `SUDO_USER`/`LOGNAME`/`USER`）。
- `rule`：规则摘要——版本号、规则 ID 列表、规则文件 SHA-256。
- `input`：输入来源——路径、字节数、内容 SHA-256（不存原文）。
- `output`：输出摘要——路径、SHA-256、总行数、处理数、跳过数、发生替换的行数。
- `prev_hash` / `hash`：SHA-256 哈希链，每条记录包含前一条的哈希。

敏感原文（手机号、邮箱、银行卡号等）只会出现在脱敏后的输出文件中，审计日志只保存计数与哈希；测试会显式扫描审计文件确保无原文泄漏。

## 防篡改与权限保护

- 审计目录权限 `0750`、审计文件 `0640`，普通用户不可写；每次打开都会重新收敛权限。
- 审计目录和文件均拒绝符号链接（`Lstat` 检查），防止被重定向到可写位置。
- 文件以只追加方式打开（`O_APPEND|O_CREATE|O_WRONLY`），单条记录一次写入并 `fsync`。
- 哈希链：重新打开时回放全部记录校验，任一字段被修改、记录被调换都会返回 `audit.ErrTampered`；`sanitize verify` 同时检查权限位与哈希链。

## 目录结构

```
cmd/sanitize/        CLI：run（执行作业）、verify（校验审计日志）
internal/rules/      规则集加载、编译与校验
internal/sanitizer/  bufio 流式逐行脱敏，输出统计摘要
internal/audit/      只追加、哈希链、权限保护的审计日志
internal/service/    编排一次作业并组装审计记录
testdata/            本地夹具：规则 JSON 与样例日志
```

## 运行

```bash
# 执行一次脱敏作业，审计记录自动追加到 -audit-dir/audit.log
go run ./cmd/sanitize run \
  -rules testdata/rules/rules_v1.json \
  -input testdata/logs/sample.log \
  -output /tmp/sanitized.log \
  -audit-dir /tmp/audit \
  -operator alice

# 校验哈希链与文件权限（被篡改或权限过宽时非零退出）
go run ./cmd/sanitize verify -audit-dir /tmp/audit

# 运行测试（全部基于 testdata 本地夹具，无网络、无外部依赖）
go test ./...
```

规则文件为 JSON：`version` 标识规则版本，`rules` 是有序的正则替换列表，
可选 `skip_pattern` 让匹配行（如注释行）整体跳过并计入跳过数；空行同样跳过。
