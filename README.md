# 漏洞分诊工作台：误报例外管理

本仓库实现漏洞分诊工作台中的“误报例外管理”入口。分析员不能永久关闭漏洞，只能提交带证据、带到期时间的误报例外；例外必须由对应包的维护者审批，并在条件变化或到期后失去抑制效果。

技术栈：Python 3.12、FastAPI、SQLite、pytest。

## 能力

- 误报例外必须包含至少一条证据和未来到期时间。
- 例外绑定创建时的可达性、包版本、部署范围快照。
- 只有对应包的维护者可以批准或拒绝例外。
- 漏洞条目的可达性、版本或部署范围任一变化，自动将待审批/已批准例外置为 `invalidated`，并取消未完成的复查任务。
- 默认在到期前 7 天生成 `expiring_soon` 复查任务；到期后例外置为 `expired`，误报抑制立即停止。
- 后台巡检定时执行；也可通过 `POST /api/maintenance/expiry-sweep` 手动触发。
- 每个例外保留完整审计事件，可追溯申请、审批、失效、到期和复查任务。

## 运行

需要 Python 3.12。使用 [uv](https://docs.astral.sh/uv/)：

```bash
uv sync --extra dev --python 3.12
uv run uvicorn app.main:app --reload
```

也可以使用模块入口：

```bash
uv run python -m app
```

服务默认监听 `http://127.0.0.1:8000`，OpenAPI 文档位于 `http://127.0.0.1:8000/docs`，健康检查为 `GET /healthz`。

不使用 uv 时：

```bash
python3.12 -m venv .venv
.venv/bin/pip install -e '.[dev]'
.venv/bin/uvicorn app.main:app --reload
```

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TRIAGE_DB_PATH` | `data/triage.db` | SQLite 文件路径 |
| `FPE_REVIEW_WINDOW_DAYS` | `7` | 到期前多少天生成复查任务 |
| `FPE_SCHEDULER_ENABLED` | `true` | 是否启用后台到期巡检 |
| `FPE_SCHEDULER_INTERVAL_SECONDS` | `60` | 后台巡检间隔（秒） |
| `TRIAGE_HOST` / `TRIAGE_PORT` | `127.0.0.1` / `8000` | `python -m app` 的监听地址 |

## 测试

```bash
uv run pytest
```

测试使用临时 SQLite 文件和可控时钟，覆盖证据校验、维护者审批权限、三类条件变化失效、到期、复查任务生成与幂等性。

## API

所有业务接口位于 `/api`：

- `POST /api/findings`、`GET /api/findings/{id}`、`PATCH /api/findings/{id}`：创建/查看/更新漏洞条目；修改条件会触发自动失效。
- `POST /api/packages/{package_name}/maintainers`：登记包维护者。
- `GET /api/packages/{package_name}/maintainers`：查看包维护者。
- `POST /api/false-positive-exceptions`：分析员提交例外。
- `GET /api/false-positive-exceptions`、`GET /api/false-positive-exceptions/{id}`：查询例外。
- `POST /api/false-positive-exceptions/{id}/approve`：包维护者批准。
- `POST /api/false-positive-exceptions/{id}/reject`：包维护者拒绝。
- `GET /api/false-positive-exceptions/{id}/events`：查看审计事件。
- `GET /api/review-tasks`、`POST /api/review-tasks/{id}/complete`：查询/完成复查任务。
- `POST /api/maintenance/expiry-sweep`：手动执行到期与复查任务巡检。

### 示例

```bash
# 1. 登记漏洞条目和包维护者
curl -s localhost:8000/api/findings -H 'content-type: application/json' -d '{
  "id": "finding-1",
  "vulnerability_id": "CVE-2026-12345",
  "package_name": "demo-package",
  "package_version": "1.0.0",
  "reachable": true,
  "deployment_scope": "production"
}'
curl -s localhost:8000/api/packages/demo-package/maintainers \
  -H 'content-type: application/json' -d '{"maintainer_id": "alice"}'

# 2. 分析员提交带证据、30 天后到期的例外
curl -s localhost:8000/api/false-positive-exceptions \
  -H 'content-type: application/json' -d '{
    "finding_id": "finding-1",
    "justification": "The vulnerable function is behind a disabled feature flag.",
    "evidence": [{
      "kind": "code_reference",
      "description": "Feature flag guard prevents the sink.",
      "reference": "src/handler.py#L42"
    }],
    "expires_at": "2026-12-30T00:00:00Z",
    "requested_by": "analyst"
  }'

# 3. 包维护者批准
curl -s localhost:8000/api/false-positive-exceptions/<exception-id>/approve \
  -H 'content-type: application/json' -d '{"approved_by": "alice"}'
```

## 状态规则

例外状态只能按以下路径流转：

```text
pending -> approved -> expired
   |           |
   +-----------+-> invalidated
pending -> rejected
```

- `pending` 和 `approved` 为活动状态；同一漏洞条目同时只能有一个活动例外。
- 条件变化只使活动例外失效，不删除历史记录。
- 条件变化包括 `reachable`、`package_version`、`deployment_scope` 的任意值变化。
- 审批时会再次比对条件快照，陈旧申请不能获批。
- 复查任务到期日等于例外到期日，默认分配给申请人，可用 `review_assignee` 指定。
