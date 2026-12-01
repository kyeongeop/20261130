"""FastAPI 依赖：提供请求级 SQLite 连接。"""

from __future__ import annotations

import os
import sqlite3
from functools import lru_cache

from app.db import connect, init_db


@lru_cache(maxsize=1)
def database_path() -> str:
    return os.environ.get("TRIAGE_DB_PATH", "triage.db")


def get_conn() -> sqlite3.Connection:
    conn = connect(database_path())
    init_db(conn)
    try:
        yield conn
    finally:
        conn.close()
