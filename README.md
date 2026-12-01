# logmask — 仓库内日志脱敏服务

Go 1.24 实现的日志脱敏处理服务。所有数据都落在仓库文件内，不依赖任何云服务或第三方库，
仅使用标准库 `bufio`、`encoding/json`、`os`（及其余标准库）完成。

## 解决的问题

测试数据里的固定示例邮箱（如 `fixture@example.com`）被一刀切脱敏，排障时无法对照。
本服务支持**基于字段、值和周围上下文的例外保留**，同时保证：

- 例外**不能覆盖明确的密钥和真实令牌**（`overridable=false` 的规则在写入期拒绝、运行期硬拦截）。
- 规则变化后可对旧例外**重新评估**，并明确展示**失效项**与**上下文未验证项**。

## 目录结构

```
cmd/logmask/            CLI 入口（mask / exception / audit / rules）
internal/mask/          规则、检测引擎、例外存储、重新评估
config/rules.json       脱敏规则（含版本号，文件哈希用于判断规则变化）
data/exceptions.json    例外清单（随仓库交付，可审计）
data/samples/input.log  示例输入
data/samples/output.masked.log  示例脱敏输出
```

## 规则模型

- 字段规则：按小写子串匹配字段名。`password`、`token`、`api_key` 等为不可覆盖；
  `email`、`phone` 等为可覆盖。
- 值规则：正则匹配内容。邮箱为可覆盖；JWT、PEM 私钥、AWS/GitHub/Slack 令牌、
  `Bearer` 令牌、密钥赋值等为不可覆盖。
- 高熵兜底：长度、香农熵、字符类别均达阈值且不含 `example/test/dummy/mock` 等占位符的串，
  识别为真实令牌并强制脱敏；占位符不会被当成真实令牌。

## 例外匹配条件（三者同时满足才生效）

- `field`：可选，限定 JSON 字段名。
- `value`：必填，必须与命中原文完全一致。
- 上下文：`--context k=v` 匹配同一 JSON 对象（含外层各级）的同级字段，可重复传入；
  `--context-text` 要求整行包含指定文本，适用于非 JSON 的纯文本日志。

## 使用

```bash
# 校验规则
go run ./cmd/logmask rules check

# 脱敏（--out 缺省写 stdout，--in 缺省读 stdin）
go run ./cmd/logmask mask --in data/samples/input.log --out /tmp/out.log

# 增加例外：示例邮箱仅在 env=test 时保留
go run ./cmd/logmask exception add \
  --value fixture@example.com --field email --context env=test \
  --note "测试夹具固定邮箱"

# 纯文本日志的上下文例外
go run ./cmd/logmask exception add \
  --value fixture@example.com --context-text "in test logs"

# 查看 / 过滤例外
go run ./cmd/logmask exception list --status invalid

# 规则变化后重新评估旧例外；带 --data 时同时复核上下文是否仍能命中
go run ./cmd/logmask audit --data data/samples/input.log
```

为真实密钥添加例外会被直接拒绝，例如 JWT、`api_key` 字段、`Bearer` 令牌。

## 重新评估的三种状态

- `active`：规则仍覆盖该值，且（提供数据时）上下文仍可命中。
- `invalid`：命中不可覆盖的密钥/令牌规则，或该值在新规则下已不再敏感；失效例外不再保留原值。
- `unverified`：静态规则仍覆盖该值，但提供的数据中没有再观察到匹配上下文。

审计依据规则文件的 SHA-256 哈希判断规则是否变化，并把最新版本/哈希回写到每条例外。

## 测试

```bash
go test ./...
go vet ./...
```
