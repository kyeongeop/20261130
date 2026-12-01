"""SQLite 存储层:连接管理、建表与演示数据."""

from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path

DEFAULT_DB_PATH = Path(__file__).resolve().parent.parent / "data" / "triage.db"

SCHEMA = """
CREATE TABLE IF NOT EXISTS cases (
    id TEXT PRIMARY KEY,
    product TEXT NOT NULL,
    package TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('critical', 'high', 'medium', 'low')),
    title TEXT NOT NULL DEFAULT '',
    assignee TEXT,
    exception_status TEXT CHECK (exception_status IN ('none', 'pending', 'approved', 'rejected')),
    version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS batches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    action TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('completed', 'undone', 'partially_undone')),
    summary TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE IF NOT EXISTS batch_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id INTEGER NOT NULL REFERENCES batches(id),
    case_id TEXT NOT NULL,
    field TEXT NOT NULL,
    old_value TEXT,
    new_value TEXT,
    status TEXT NOT NULL DEFAULT 'applied' CHECK (status IN ('applied', 'undone'))
);

CREATE INDEX IF NOT EXISTS idx_cases_filter ON cases (product, package, severity);
CREATE INDEX IF NOT EXISTS idx_batch_items_batch ON batch_items (batch_id);
"""


def connect(db_path: str | Path = DEFAULT_DB_PATH) -> sqlite3.Connection:
    path = Path(db_path)
    if path != Path(":memory:"):
        path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(path), isolation_level=None)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys = ON")
    conn.execute("PRAGMA journal_mode = WAL")
    return conn


def init_db(conn: sqlite3.Connection) -> None:
    conn.executescript(SCHEMA)


@contextmanager
def transaction(conn: sqlite3.Connection) -> Iterator[sqlite3.Connection]:
    """显式事务:全部成功才提交,任一失败整体回滚."""
    conn.execute("BEGIN IMMEDIATE")
    try:
        yield conn
    except Exception:
        conn.execute("ROLLBACK")
        raise
    else:
        conn.execute("COMMIT")


def seed_demo_data(conn: sqlite3.Connection) -> int:
    """写入演示案件,返回写入条数(已存在则跳过)."""
    demo_cases = [
        ("CASE-0001", "payment", "openssl", "critical", "OpenSSL 缓冲区溢出", None, None),
        ("CASE-0002", "payment", "openssl", "high", "OpenSSL 证书校验绕过", "alice", None),
        ("CASE-0003", "payment", "log4j", "high", "Log4j 远程代码执行", None, "pending"),
        ("CASE-0004", "payment", "log4j", "medium", "Log4j 信息泄露", "bob", "none"),
        ("CASE-0005", "gateway", "nginx", "critical", "Nginx 请求走私", None, None),
        ("CASE-0006", "gateway", "nginx", "low", "Nginx 版本暴露", "carol", "approved"),
        ("CASE-0007", "gateway", "envoy", "medium", "Envoy 配置缺陷", None, None),
        ("CASE-0008", "portal", "spring", "high", "Spring 表达式注入", "alice", None),
        ("CASE-0009", "portal", "spring", "medium", "Spring 路径遍历", None, "rejected"),
        ("CASE-0010", "portal", "log4j", "low", "Log4j 日志伪造", None, None),
    ]
    inserted = 0
    with transaction(conn):
        for row in demo_cases:
            cur = conn.execute(
                """
                INSERT OR IGNORE INTO cases
                    (id, product, package, severity, title, assignee, exception_status)
                VALUES (?, ?, ?, ?, ?, ?, ?)
                """,
                row,
            )
            inserted += cur.rowcount
    return inserted

