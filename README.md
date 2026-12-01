# 漏洞分诊工作台

一个基于 FastAPI + SQLite 的漏洞分诊原型。关闭漏洞不再依赖单独一句“已修复”，而是必须形成可核验的修复证据闭环。

## 关闭规则

关闭页提供四类修复证据，并且允许同一类证据录入多条：

- 关联提交：提交 SHA 或代码仓库提交链接
- 回归测试：测试用例路径、用例 ID 或 CI 测试报告
- 发布版本：包含修复的版本号或发布记录
- 验证人：完成复测的人及身份/联系方式

提交闭环时由服务端重新读取全部证据：

- 四类证据均至少有一条：漏洞直接进入 `closed`
- 任意一类缺失：漏洞只能进入 `pending_review`，页面会列出缺失项
- 已关闭漏洞：证据冻结，不允许继续追加或重复关闭

每次闭环提交都会在 `closure_reviews` 中保留结果、缺失证据快照和复核说明。

## 技术栈

- Python 3.12
- FastAPI + Jinja2
- SQLite（标准库 `sqlite3`，无需 ORM）
- pytest + FastAPI TestClient

## 启动

```bash
uv sync --python 3.12 --extra test
source .venv/bin/activate
uvicorn app.main:app --reload
```

打开 <http://127.0.0.1:8000>。首次启动会创建 `data/triage.db`，并从
`fixtures/vulnerabilities.json` 导入演示数据。

可使用环境变量调整存储位置：

```bash
TRIAGE_DB_PATH=/tmp/triage.db TRIAGE_FIXTURES_PATH=fixtures/vulnerabilities.json \
  uvicorn app.main:app --reload
```

未设置时默认使用仓库内 `data/triage.db` 和 `fixtures/vulnerabilities.json`。

## 测试

```bash
.venv/bin/python -m pytest
```

测试全部使用 pytest，种子数据直接读取仓库内的 `fixtures/vulnerabilities.json`，
每个测试使用独立的临时 SQLite 数据库。

覆盖的关键行为：

- 关闭页展示四类结构化证据，而不是单一说明字段
- 同类多条证据完整保留
- 缺少证据时提交后只能进入待复核
- 四类证据齐备后可以关闭
- 待复核漏洞补齐证据后可以关闭
- 空白证据被拒绝
- 已关闭漏洞的证据不可再修改

## 目录

```text
app/
  main.py          FastAPI 路由与页面渲染
  domain.py        证据类型、校验与闭环判定
  services.py      查询、追加证据、状态转换
  db.py            SQLite schema、连接与夹具导入
  templates/       工作台、详情、关闭页
  static/          页面样式
fixtures/
  vulnerabilities.json  仓库内种子数据
tests/
  conftest.py      pytest 应用与数据库夹具
  test_workbench.py
```

该原型未实现登录鉴权，部署到共享环境前应置于现有身份认证与权限控制之后。
