# 漏洞分诊工作台 —— 修复时限策略

把“所有漏洞统一 7 天期限”升级为**可配置的期限规则引擎**：组合
**可达性、资产暴露、数据等级、现有例外**四个维度计算到期时间，并在案件上
记录命中的规则与版本。规则修改只影响新案件，历史案件只有在显式调用
单案/批量重算时才会变化。

技术栈：Python 3.12 · FastAPI · SQLite（标准库 `sqlite3`）· pytest。
不依赖 Redis、消息队列或任何外部账号服务。

## 快速开始

```bash
python3.12 -m venv .venv
. .venv/bin/activate
pip install -r requirements.txt

uvicorn app.main:app --reload          # 默认数据库 triage.db，可用 TRIAGE_DB_PATH 覆盖
pytest                                  # 33 个测试
```

服务启动后访问 `http://127.0.0.1:8000/docs` 查看交互式 API 文档。

## 规则如何命中

每条规则包含一组可选条件和一个修复期限（天）：

| 条件字段 | 含义 |
| --- | --- |
| `reachability` | `internet` / `internal` / `isolated`，缺省表示不限制 |
| `exposure` | `public_service` / `employee_facing` / `restricted`，缺省不限制 |
| `min_data_level` | 数据等级下限：`public < internal < confidential < restricted` |
| `exception_required` | `any`（不关心）/ `required`（必须有有效例外）/ `forbidden`（必须无例外） |

匹配时按 `priority` 升序（同级按 id）逐条评估，**第一条全部条件满足的规则生效**；
没有任何规则命中时使用兜底期限 7 天（即改造前的统一期限），并在响应中以
`fallback_used=true` 标识。

到期时间计算：

```
due_at = discovered_at + 命中规则的 deadline_days + 有效例外延长天数之和
```

- 例外带 `expires_at`，过期后自动失效；多个有效例外的延长天数叠加。
- 登记/过期例外不会自动改动案件，需要显式重算。
- 所有时间按 UTC 存储与返回。

内置 6 条种子规则（互联网高敏感 3 天、互联网 7 天、内网高敏感 14 天、
内网 21 天、隔离区 30 天、有例外 45 天），均可通过 API 调整。

## “规则修改不回改历史”如何保证

- 规则是版本化的：每次修改 `version + 1`，同时全局 `policy_version` 递增。
- 案件保存命中时的快照：`matched_rule_id / matched_rule_name /
  matched_rule_version / deadline_days`，之后规则再怎么改，案件字段不变。
- 只有两个入口会重算案件：`POST /cases/{id}/recalculate` 与
  `POST /recalculations`（批量）。批量接口返回重算数、实际变化数和前后策略版本。
- 被案件快照引用的规则拒绝删除（409），可改为停用；停用规则在匹配时跳过。

## API 一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/health` | 健康检查与兜底期限 |
| GET | `/rules` | 按优先级列出规则 |
| POST | `/rules` | 新建规则 |
| GET/PATCH/DELETE | `/rules/{id}` | 查看 / 修改（升版本）/ 删除 |
| GET | `/rules/policy-version` | 当前策略版本号 |
| POST | `/evaluations` | 按给定事实试算命中规则与到期时间，不落库 |
| POST | `/cases` | 创建案件并立即计算到期时间 |
| GET | `/cases`、`/cases/{id}` | 案件列表 / 详情（含命中规则快照） |
| POST | `/cases/{id}/recalculate` | 显式重算单个案件 |
| POST | `/recalculations` | 显式批量重算全部案件 |
| POST | `/exceptions` | 登记例外（延长天数 + 可选过期时间） |
| GET | `/cases/{id}/exceptions` | 查看案件例外 |

## 目录结构

```
app/
  main.py              # FastAPI 应用装配
  dependencies.py      # 请求级 SQLite 连接
  db.py                # 表结构、连接、种子规则
  api/                 # rules / cases / exceptions 路由
  policy/
    enums.py           # 四个维度的枚举与数据等级序
    models.py          # Pydantic 请求/响应模型
    engine.py          # 纯函数规则引擎（匹配 + 到期计算）
    repository.py      # 仓储：版本化、重算编排、例外生效
    serializers.py     # 数据库行到响应模型
    timeutil.py        # UTC 时间工具
tests/                 # 引擎、仓储、API 三层测试
```
