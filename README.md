# 补丁存在性验证工作台

面向漏洞分诊的补丁存在性验证服务。系统不只看版本号，还可以检查源码、配置、
文本或二进制制品中的补丁特征，解决发行版回移补丁但版本号不变的重复误报问题。

技术栈固定为 Python 3.12、FastAPI、SQLite 和 pytest；不依赖 Redis、消息队列、
外部账号服务或任何外部判定 API。

## 判定模型

每次验证由两类特征组成：

- **版本特征**：`compare`、`exact`、`regex`。支持 Debian、RPM、SemVer 和通用
  比较器；`auto` 会根据发行版名称自动选择。
- **代码/二进制特征**：`text`、`binary`、`sha256`。支持包含、正则、完整匹配，
  文本编码支持 `utf-8`、`latin-1`，二进制支持十六进制特征。

特征带有语义信号：

- `signal=patched`：命中表示补丁存在。
- `signal=vulnerable`：命中表示漏洞代码仍存在。
- `when_missing`：特征未命中或文件无法读取时的处理，可选 `unknown`（默认）、
  `patched`、`unpatched`。

判定优先级如下：

1. 代码/二进制特征优先于版本特征。
2. 同一证据层中同时命中已修补和未修补信号时，结论为 `unknown`。
3. 没有任何决定性证据时结论为 `unknown`；单个特征不可读不会掩盖其他层已有的
   决定性证据。

因此，“版本低于修复版本，但二进制中已有回移补丁标记”会判定为 `patched`；
“版本已经达到修复版本，但漏洞符号仍存在”会判定为 `unpatched`。

对外结论值固定为 `patched`、`unpatched`、`unknown`。

## 启动

```bash
python3.12 -m venv .venv
.venv/bin/pip install -e '.[dev]'
.venv/bin/uvicorn app.main:app --host 127.0.0.1 --port 8000
```

默认数据库为 `data/verification.db`。可通过环境变量覆盖：

```bash
PATCH_VERIFY_DATABASE=/var/lib/patch-verify/verification.db \
PATCH_VERIFY_MAX_SCAN_BYTES=67108864 \
.venv/bin/uvicorn app.main:app
```

接口文档位于 `http://127.0.0.1:8000/docs`，健康检查为 `GET /healthz`。

## API 流程

主入口为 `/api/v1/verifications`，同时提供
`/api/v1/patch-verifications` 兼容入口。

### 1. 创建验证案例

```http
POST /api/v1/verifications
Content-Type: application/json
```

```json
{
  "vulnerability_id": "CVE-2024-12345",
  "package_name": "libdemo",
  "distro": "debian",
  "installed_version": "1.2.3-1",
  "vulnerable_below": "1.2.4",
  "version_features": [
    {
      "id": "distro-revision",
      "kind": "regex",
      "signal": "patched",
      "pattern": "^1\\.2\\.3-.+\\+deb12u[5-9]$"
    }
  ],
  "artifact_features": [
    {
      "id": "backport-marker",
      "kind": "text",
      "path": "/usr/share/doc/libdemo/CVE-2024-12345.patch",
      "pattern": "fix-for-CVE-2024-12345",
      "signal": "patched"
    },
    {
      "id": "vulnerable-symbol",
      "kind": "binary",
      "path": "/usr/lib/x86_64-linux-gnu/libdemo.so.1",
      "pattern": "demo_unsafe_parse",
      "encoding": "latin-1",
      "signal": "vulnerable"
    }
  ]
}
```

常用版本快捷字段可直接放在顶层：

- `fixed_version`：安装版本大于等于该值时提供 `patched` 版本证据，小于该值时提供
  `vulnerable` 版本证据；代码/二进制证据仍可覆盖版本结论。
- `vulnerable_below`：安装版本小于该值时提供 `vulnerable` 版本证据。
- `patched_version_regex` / `vulnerable_version_regex`：通过发行版修订号等版本特征判定。

`text` 与 `binary` 特征字段：

| 字段 | 说明 |
| --- | --- |
| `path` | 服务主机的绝对或相对文件路径 |
| `pattern` | 文本、二进制或十六进制特征 |
| `match_mode` | `contains`、`regex`、`exact` |
| `encoding` | `utf-8`、`latin-1`、`hex` |
| `case_sensitive` | 是否区分大小写，默认 `true` |
| `when_missing` | 文件缺失/不可读时的信号，默认 `unknown` |
| `max_bytes` | 单文件读取上限，不超过服务配置上限 |

`sha256` 特征的 `pattern` 必须是 64 位十六进制摘要。

### 2. 执行验证

```http
POST /api/v1/verifications/{id}/evaluate
```

响应中的 `assessment` 包含结论、理由和逐条证据。每一条证据会记录特征来源、
是否命中、是否可判定、实际观察值，以及文件路径。

```json
{
  "status": "assessed",
  "conclusion": "patched",
  "assessment": {
    "conclusion": "patched",
    "rationale": "Decisive artifact evidence indicates the patch is present.",
    "evidence": [
      {
        "feature_id": "backport-marker",
        "source": "artifact",
        "kind": "text",
        "signal": "patched",
        "matched": true,
        "decidable": true
      }
    ]
  }
}
```

重新执行评估会清除旧的确认状态，防止人工确认与最新证据不一致。

### 3. 人工确认

```http
POST /api/v1/verifications/{id}/confirm
Content-Type: application/json
```

```json
{
  "conclusion": "patched",
  "confirmed_by": "analyst-name",
  "note": "已核对发行版回移补丁和二进制符号"
}
```

确认结论必须与评估结论一致；如需人工改判，必须填写 `note` 记录理由。
只有已确认案例才能生成验证包。

### 4. 生成和下载验证包

```http
POST /api/v1/verifications/{id}/packages
GET /api/v1/packages/{package_id}
GET /api/v1/packages/{package_id}/download
```

ZIP 验证包保存在 SQLite 中，包含：

- `manifest.json`：案例元数据、最终结论、确认人和文件摘要。
- `verification_case.json`：可复用的版本及代码/二进制特征。
- `assessment.json`、`confirmation.json`：原始评估证据和人工确认记录。
- `verify.py`、`verifier_versions.py`：只依赖 Python 标准库的离线复跑器。
- `SHA256SUMS`：包内文件完整性校验。

在解压目录中离线复跑：

```bash
python3 verify.py --verify-package
python3 verify.py --expect patched
python3 verify.py \
  --artifact backport-marker=/new/host/path/CVE-2024-12345.patch \
  --installed-version 1.2.3-1 \
  --expect patched
```

`--artifact FEATURE_ID=PATH` 可重复使用，用于目标机路径变化时覆盖包内绝对路径。
退出码：`0` 为执行成功且满足 `--expect`，`1` 为结论不符，`2` 为无法执行验证。

## 查询

```http
GET /api/v1/verifications?vulnerability_id=CVE-2024-12345&status=confirmed
GET /api/v1/verifications/{id}
GET /api/v1/verifications/{id}/packages
```

列表支持 `vulnerability_id`、`package_name`、`status`、`limit`、`offset`。

## 测试

```bash
.venv/bin/python -m pytest
```

测试覆盖版本比较、版本特征、文本/二进制/哈希特征、证据冲突、未知结论、
人工确认门禁、SQLite 持久化，以及导出包的完整性校验和离线复跑。

## 目录

```text
app/
  main.py                 FastAPI 应用和路由
  schemas.py              请求、响应和证据模型
  evaluator.py            特征提取与判定
  versions.py             Debian/RPM/SemVer/通用版本比较
  repository.py           SQLite 持久化
  service.py              验证、确认、打包流程
  package.py              可复用 ZIP 生成
  package_assets/verify.py  标准库离线复跑器
tests/                    pytest 测试
```

服务默认面向受控分诊主机运行。`artifact_features.path` 可读取服务进程有权限访问的
文件，部署时应使用最小权限账号并限制接口访问范围。
