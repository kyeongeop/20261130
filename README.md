# 检测规则编排平台：离线部署包

本项目实现一个无外部数据库、无网络依赖的离线部署包工具。部署包包含检测规则、变量、规则引擎版本要求、依赖版本和校验清单；接收端始终先校验，再决定正式安装或仅试运行。

## 包格式

一个包是包含 `manifest.json` 的目录，`manifest.json` 也可以单独传递。所有内容内嵌在清单中，接收端不需要访问规则平台或制品库。

```json
{
  "schema_version": "1.0",
  "package_id": "detections-2026-12",
  "created_at": "2026-12-01T01:02:03Z",
  "engine": {
    "name": "detection-engine",
    "min_version": "2.0.0",
    "max_version": "2.9.9"
  },
  "rules": [
    {
      "id": "auth-bruteforce",
      "version": "1.0.0",
      "severity": "high",
      "pattern": "^login failed for ${ACCOUNT}$"
    }
  ],
  "variables": [
    {
      "name": "ACCOUNT",
      "value": "admin"
    }
  ],
  "dependencies": [
    {
      "name": "normalizer",
      "version": "1.4.2"
    }
  ],
  "validation_checklist": [
    {
      "id": "manifest.schema",
      "description": "schema version is supported",
      "required": true
    }
  ]
}
```

字段约束：

- `schema_version` 必须为 `1.0`；`package_id`、规则 ID、依赖名和引擎名只允许字母、数字、点、下划线和连字符。
- 规则版本、依赖版本和引擎版本使用三段式 SemVer，例如 `2.1.0`；引擎可额外声明 `max_version`。
- 规则 `pattern` 使用 Go `regexp`（RE2）语法。`${NAME}` 必须是包内已声明的变量，接收端会替换后重新编译正则。
- `variables`、`dependencies`、`validation_checklist` 字段必须存在；无内容时使用空数组。
- 校验清单是“要求接收端执行哪些检查”，不是可信的校验结果。接收端会忽略生产者声称的状态并独立复算。

## 校验与安装

接收端先执行下列 9 项检查，任何硬错误都会拒绝包且不写入状态目录：

1. `manifest.schema`：清单格式版本受支持。
2. `package.id`：包 ID 合法，可安全用作目录名。
3. `engine.requirement`：引擎版本要求格式合法，并与本机已安装版本兼容。
4. `rules.structure`：至少有一条规则，规则 ID 唯一，版本合法。
5. `rules.regexp`：每条规则的正则均可编译。
6. `variables.unique`：变量名合法且唯一。
7. `variables.references`：规则引用的变量均已声明。
8. `dependencies.versions`：每个依赖都有合法版本。
9. `checklist.required`：包声明了全部必需清单项，且没有接收端不支持的必需项。

决策规则：

- 结构、正则、变量或引擎兼容性校验失败：`rejected`，不创建 `current/`、`trials/` 或临时状态。
- 任一依赖缺少版本，或引擎缺少 `min_version`：包可进入 `trial`，但 `installable=false`。
- 只校验、未提供本机引擎版本时会拒绝，避免绕过引擎兼容性检查。
- 试运行写入 `state/trials/<package-id>/`，绝不读取或替换 `state/current/` 中的现有规则。
- 只有完整有效的包才会发布到 `state/current/`；目录通过同目录暂存和重命名原子替换。

## 命令

```sh
# 生产端生成包；自动补齐时间、格式版本和标准校验清单，不会补造缺失依赖版本
go run ./cmd/offpkg create -input examples/input.json -out dist/detections-2026-12

# 接收端只校验，不写任何状态
go run ./cmd/offpkg validate \
  -package dist/detections-2026-12 \
  -engine-version 2.3.0

# 接收端校验后部署；缺依赖版本时自动进入 trials/，不覆盖 current/
go run ./cmd/offpkg install \
  -package dist/detections-2026-12 \
  -state ./state \
  -engine-version 2.3.0

# 指定版本包也先试运行
go run ./cmd/offpkg install \
  -package dist/detections-2026-12 \
  -state ./state \
  -engine-version 2.3.0 \
  -trial
```

`RULE_ENGINE_VERSION` 可作为 `-engine-version` 的默认值。`validate` 和 `install` 都支持 `-json` 输出，便于隔离网内的脚本采集结果。

部署目录会生成 `manifest.json`、`rules.json`、`variables.json`、`engine-requirements.json`、`validation-checklist.json`、`validation-report.json` 和 `deployment.json`。

## Go 接口

```go
report := offline.ValidateManifest(manifest, "2.3.0")
if !report.Valid {
    // 拒绝并保持现有规则不变
}
result, err := offline.InstallManifest(manifest, offline.InstallOptions{
    StateDir:               "./state",
    InstalledEngineVersion: "2.3.0",
})
```

`InstallManifest` 和 `InstallPackage` 总会重新执行校验，调用方不能传入预先计算的通过结果来跳过接收端检查。

## 测试

```sh
go test ./...
```

测试只使用临时目录和内存数据，不连接外部数据库或网络。
