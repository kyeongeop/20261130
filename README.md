# 漏洞函数可达性分诊工作台

SBOM 通常按包版本报出大量漏洞，其中很多在项目实际调用路径上并不可达。本工作台读取
**项目入口、源码静态调用图、漏洞函数清单**，对每个漏洞函数给出三级结论与证据路径：

- `reachable`（可达）：存在从项目入口到漏洞函数的完整调用链，附带调用路径。
- `unreachable`（不可达）：源码中有引用，但只存在于无入口可达的死代码中。
- `unknown`（未知）：源码未引用该函数，或调用经动态分派无法静态解析。

核心原则：**绝不仅凭包版本号宣称可达**。版本号只作为展示元数据，不参与判定；
没有源码调用证据时，结论只能是 `unknown`，不能是 `reachable`。

## 技术栈

- Python 3.12
- FastAPI（HTTP 分诊接口）
- SQLite（分析批次、调用图、分诊结论持久化，标准库 `sqlite3`）
- pytest（测试套件）

## 目录结构

- `app/analyzer/graph.py`：基于 `ast` 的静态调用图构建与入口识别
- `app/analyzer/triage.py`：入口 BFS 与三级可达性判定、证据路径收集
- `app/analyzer/loader.py`：漏洞函数清单与显式入口清单加载
- `app/analyzer/storage.py`：SQLite 持久化与按结论/漏洞 ID 查询
- `app/analyzer/service.py`：一次完整分诊的编排入口
- `app/main.py`：FastAPI 工作台接口
- `app/cli.py`：命令行入口
- `examples/`：漏洞清单与入口清单示例
- `tests/fixtures/sample_shop/`：覆盖三类结论的示例项目
- `tests/`：pytest 测试（25 个用例）

## 环境准备

```bash
uv venv --python 3.12 .venv
uv pip install --python .venv/bin/python -r requirements.txt
```

如本机代理拦截 PyPI，可绕过代理安装：

```bash
env -u http_proxy -u https_proxy -u all_proxy \
  uv pip install --python .venv/bin/python -r requirements.txt
```

## 运行入口

命令行（对示例项目执行一次分诊，结果写入 SQLite 并打印 JSON）：

```bash
.venv/bin/python -m app.cli tests/fixtures examples/vulnerabilities.json \
  --entries examples/entries.json --db triage.db
```

FastAPI HTTP 服务：

```bash
# 运行入口：uvicorn 启动 ASGI 应用
.venv/bin/uvicorn app.main:app --reload
```

接口：

- `POST /analyses`：提交 `source_root`、`vulnerability_manifest`、可选 `entry_manifest`
- `GET /triage-results?verdict=reachable|unreachable|unknown`：按结论筛选
- `GET /triage-results/{vuln_id}`：单条漏洞的结论与证据路径
- `GET /health`：健康检查
- 交互式文档：`http://127.0.0.1:8000/docs`

调用示例：

```bash
curl -s -X POST http://127.0.0.1:8000/analyses \
  -H 'Content-Type: application/json' \
  -d '{"source_root": "tests/fixtures",
       "vulnerability_manifest": "examples/vulnerabilities.json"}'
```

## 测试命令

```bash
.venv/bin/python -m pytest
```

预期：`25 passed`。测试覆盖调用图解析、FastAPI 路由与 `__main__` 入口识别、
三级分诊结论与证据路径、SQLite 持久化、HTTP 接口以及“版本号不能单独证明可达”规则。

## 输入数据格式

漏洞函数清单 `examples/vulnerabilities.json`（数组）：

```json
[
  {
    "vuln_id": "CVE-2026-1001",
    "package": "vulnpkg",
    "package_version": "1.2.3",
    "vulnerable_function": "vulnpkg.legacy.load",
    "summary": "legacy.load 反序列化不可信输入导致 RCE"
  }
]
```

可选显式入口清单 `examples/entries.json`（全限定函数名数组）。未提供时，
工具自动识别 FastAPI 路由装饰器（`@app.get` 等）与 `if __name__ == "__main__"` 守卫调用。

## 判定规则说明

- 调用边分为 `internal`（项目内函数，可继续追踪）、`external`（第三方/标准库，
  在项目边界终止）、`unresolved`（动态分派等无法静态解析）。
- 从所有入口沿 `internal` 边做 BFS；漏洞函数的调用点位于可达函数内且可解析时判
  `reachable`，并输出入口到漏洞函数的完整路径。
- 仅有死代码引用时判 `unreachable`；动态分派或源码无任何引用时判 `unknown`。
- 动态分派（如 `getattr(obj, name)()`）不会被猜测成具体函数，避免误报可达。
