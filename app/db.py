"""SQLite 连接、表结构与初始规则。

仅使用标准库 sqlite3，不引入 ORM；时间统一以 UTC ISO-8601 字符串存储。
"""

from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path

from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability

SCHEMA = """
CREATE TABLE IF NOT EXISTS policy_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS deadline_rules (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    name               TEXT NOT NULL,
    description        TEXT NOT NULL DEFAULT '',
    priority           INTEGER NOT NULL,
    deadline_days      INTEGER NOT NULL CHECK (deadline_days >= 0),
    reachability       TEXT,
    exposure           TEXT,
    min_data_level     TEXT,
    exception_required TEXT NOT NULL DEFAULT 'any',
    enabled            INTEGER NOT NULL DEFAULT 1,
    version            INTEGER NOT NULL DEFAULT 1,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cases (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    title                  TEXT NOT NULL,
    reachability           TEXT NOT NULL,
    exposure               TEXT NOT NULL,
    data_level             TEXT NOT NULL,
    discovered_at          TEXT NOT NULL,
    due_at                 TEXT NOT NULL,
    matched_rule_id        INTEGER REFERENCES deadline_rules(id),
    matched_rule_name      TEXT,
    matched_rule_version   INTEGER,
    deadline_days          INTEGER NOT NULL,
    extension_days         INTEGER NOT NULL DEFAULT 0,
    applied_exception_ids  TEXT NOT NULL DEFAULT '',
    fallback_used          INTEGER NOT NULL DEFAULT 0,
    recalculated_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS exceptions (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id        INTEGER NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    reason         TEXT NOT NULL,
    extension_days INTEGER NOT NULL CHECK (extension_days >= 0),
    expires_at     TEXT,
    created_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_rules_priority ON deadline_rules(priority);
CREATE INDEX IF NOT EXISTS idx_exceptions_case ON exceptions(case_id);
"""


SEED_RULES: list[dict] = [
    {
        "name": "互联网暴露且高敏感数据",
        "description": "外网可达、对公服务且承载机密级及以上数据",
        "priority": 10,
        "deadline_days": 3,
        "reachability": Reachability.INTERNET.value,
        "exposure": Exposure.PUBLIC_SERVICE.value,
        "min_data_level": DataLevel.CONFIDENTIAL.value,
        "exception_required": ExceptionRequirement.ANY.value,
    },
    {
        "name": "互联网可达漏洞",
        "description": "任何从互联网可达的资产",
        "priority": 20,
        "deadline_days": 7,
        "reachability": Reachability.INTERNET.value,
        "exposure": None,
        "min_data_level": None,
        "exception_required": ExceptionRequirement.ANY.value,
    },
    {
        "name": "内网高敏感数据",
        "description": "内网可达且承载机密级及以上数据",
        "priority": 30,
        "deadline_days": 14,
        "reachability": Reachability.INTERNAL.value,
        "exposure": None,
        "min_data_level": DataLevel.CONFIDENTIAL.value,
        "exception_required": ExceptionRequirement.ANY.value,
    },
    {
        "name": "内网常规漏洞",
        "description": "内网可达的普通资产",
        "priority": 40,
        "deadline_days": 21,
        "reachability": Reachability.INTERNAL.value,
        "exposure": None,
        "min_data_level": None,
        "exception_required": ExceptionRequirement.ANY.value,
    },
    {
        "name": "隔离区漏洞",
        "description": "隔离网络中的资产，处置节奏最宽松",
        "priority": 50,
        "deadline_days": 30,
        "reachability": Reachability.ISOLATED.value,
        "exposure": None,
        "min_data_level": None,
        "exception_required": ExceptionRequirement.ANY.value,
    },
    {
        "name": "已获批例外的漏洞",
        "description": "存在有效例外时给予更宽松的处置窗口",
        "priority": 60,
        "deadline_days": 45,
        "reachability": None,
        "exposure": None,
        "min_data_level": None,
        "exception_required": ExceptionRequirement.REQUIRED.value,
    },
]


def connect(db_path: str | Path) -> sqlite3.Connection:
    conn = sqlite3.connect(
        str(db_path),
        detect_types=sqlite3.PARSE_DECLTYPES,
        check_same_thread=False,
    )
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys = ON")
    conn.execute("PRAGMA journal_mode = WAL")
    return conn


def init_db(conn: sqlite3.Connection, *, seed: bool = True) -> None:
    conn.executescript(SCHEMA)
    conn.execute("INSERT OR IGNORE INTO policy_meta(key, value) VALUES ('policy_version', '1')")
    if seed and conn.execute("SELECT COUNT(*) FROM deadline_rules").fetchone()[0] == 0:
        from app.policy.timeutil import utcnow_iso

        now = utcnow_iso()
        conn.executemany(
            """
            INSERT INTO deadline_rules
                (name, description, priority, deadline_days, reachability, exposure,
                 min_data_level, exception_required, enabled, version, created_at, updated_at)
            VALUES
                (:name, :description, :priority, :deadline_days, :reachability, :exposure,
                 :min_data_level, :exception_required, 1, 1, :now, :now)
            """,
            [{**rule, "now": now} for rule in SEED_RULES],
        )
    conn.commit()


@contextmanager
def session(conn: sqlite3.Connection) -> Iterator[sqlite3.Connection]:
    try:
        yield conn
        conn.commit()
    except Exception:
        conn.rollback()
        raise
