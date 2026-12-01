# 漏洞分诊工作台 · 工单双向同步

本仓库实现漏洞分诊工作台与外部工单系统的双向同步。技术栈为 Python 3.12、
FastAPI、SQLite 和 pytest，本地案件、远端工单、同步基线、冲突版本与审计事件
均保存在 SQLite 中。工作台页面和 API 入口都在本仓库内。

## 运行

```bash
uv sync --extra test
uv run vuln-triage-sync
```

打开 <http://127.0.0.1:8000/> 进入工作台，OpenAPI 文档位于
<http://127.0.0.1:8000/docs>。也可以直接运行：

```bash
uv run uvicorn app.main:app --reload
```

默认数据库为 `data/triage.db`。数据库为空时会从 `fixtures/cases.json` 和
`fixtures/remote_tickets.json` 导入演示数据。需要重新生成演示库时删除该文件后
重启即可。

可用环境变量：

- `TRIAGE_DB_PATH`：SQLite 文件路径。
- `TRIAGE_FIXTURE_DIR`：初始化 fixture 目录。
- `TRIAGE_HOST` / `TRIAGE_PORT`：`vuln-triage-sync` 的监听地址和端口。

## 字段映射

| 本地案件字段 | 远端工单字段 | 含义 |
| --- | --- | --- |
| `assignee` | `owner` | 负责人 |
| `due_date` | `deadline` | 期限 |
| `status` | `status` | 状态 |
| `evidence_id` | `evidence_number` | 证据编号 |

映射定义在 `app/domain.py`，可通过 `GET /api/field-mapping` 查询。首次同步时，
若远端没有对应工单，会按案件号创建工单并写入全部映射字段；若已有同案件号工单，
值一致则直接建立关联，值不一致则保留两版并建立人工合并冲突。

## 同步规则与防循环

每次关联都会保存一份“上次共同基线”快照。同步时分别比较本地当前值、远端当前值
与基线，而不是简单用一侧覆盖另一侧：

- 只有本地变化：推送到远端，并刷新基线。
- 只有远端变化：拉取到本地，不向远端回写，并刷新基线。
- 两边修改不同字段，或同一字段改成相同值：自动合并并刷新基线。
- 两边修改同一字段且值不同：不覆盖任何一侧，保存 `local_snapshot`、
  `remote_snapshot` 和 `baseline_snapshot`，建立待处理冲突。
- 冲突未解决前重复同步：返回已有冲突（`conflict_open`），不产生新冲突，也不写回。
- 人工合并：把选定或填写的合并值在同一事务中写入本地和远端，随后刷新基线。

因此“由本系统推送后远端版本号变化”不会被当作远端修改再次拉回，形成回写循环；
推送、拉取、自动合并和人工合并后再次同步均为 `in_sync`。

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/cases` | 案件列表及关联工单、基线 |
| `PATCH` | `/api/cases/{case_id}` | 修改本地负责人、期限、状态、证据编号 |
| `POST` | `/api/cases/{case_id}/sync` | 同步单个案件 |
| `POST` | `/api/sync` | 同步全部案件 |
| `GET` | `/api/tickets/{ticket_id}` | 查看远端工单 |
| `PATCH` | `/api/tickets/{ticket_id}` | 模拟外部工单系统更新 |
| `GET` | `/api/conflicts?status=open` | 查询冲突，`status` 可为 `open`、`resolved`、`all` |
| `POST` | `/api/conflicts/{id}/resolve` | 人工合并 |
| `GET` | `/api/field-mapping` | 查询字段映射 |

人工合并示例：

```json
{
  "strategy": "local",
  "values": {
    "assignee": "合并后负责人",
    "due_date": "2026-12-24",
    "status": "in_progress",
    "evidence_id": "EVD-MERGED-002"
  }
}
```

`strategy` 可取 `local` 或 `remote` 作为未指定字段的底稿，`values` 会覆盖底稿。
也可以省略 `values` 直接采用某一整版。冲突记录中的两版原始快照会永久保留。

## 测试

```bash
uv run pytest
```

测试统一使用 pytest，数据库和 fixture 均来自 `tests/` 与仓库根目录
`fixtures/`。覆盖首次建单、字段映射、本地推送、远端拉取、不同字段自动合并、
同值收敛、同字段冲突、重复同步幂等、人工合并及合并后防回写等场景。

## 代码结构

```text
app/main.py              FastAPI 入口与 HTTP 接口
app/services/sync.py     双向同步、冲突判定和人工合并
app/repository.py        SQLite 数据访问与审计
app/schema.sql           表结构（案件、工单、基线、冲突、事件）
app/static/index.html    漏洞分诊工作台页面
fixtures/                初始案件与远端工单数据
tests/                   pytest 端到端测试
```
