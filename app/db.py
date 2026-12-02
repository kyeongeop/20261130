"""SQLite schema and connection helpers."""

from __future__ import annotations

import json
import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path


SCHEMA = """
CREATE TABLE IF NOT EXISTS import_runs (
    id INTEGER PRIMARY KEY,
    source TEXT NOT NULL,
    file_path TEXT NOT NULL,
    started_at TEXT NOT NULL DEFAULT (datetime('now')),
    finished_at TEXT,
    total INTEGER NOT NULL DEFAULT 0,
    created INTEGER NOT NULL DEFAULT 0,
    updated INTEGER NOT NULL DEFAULT 0,
    skipped INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cases (
    id INTEGER PRIMARY KEY,
    canonical_type TEXT NOT NULL,
    canonical_value TEXT NOT NULL,
    cve_id TEXT,
    title TEXT,
    summary TEXT,
    severity TEXT NOT NULL DEFAULT 'UNKNOWN',
    cvss_score REAL,
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (canonical_type, canonical_value)
);

CREATE TABLE IF NOT EXISTS advisories (
    id INTEGER PRIMARY KEY,
    case_id INTEGER REFERENCES cases(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    source_uid TEXT NOT NULL,
    cve_id TEXT,
    content_hash TEXT NOT NULL,
    title TEXT,
    summary TEXT,
    severity TEXT NOT NULL,
    cvss_score REAL,
    cvss_vector TEXT,
    cvss_version TEXT,
    raw_record TEXT NOT NULL,
    import_run_id INTEGER REFERENCES import_runs(id),
    UNIQUE (source, source_uid)
);

CREATE TABLE IF NOT EXISTS packages (
    id INTEGER PRIMARY KEY,
    advisory_id INTEGER NOT NULL REFERENCES advisories(id) ON DELETE CASCADE,
    purl TEXT NOT NULL,
    ecosystem TEXT NOT NULL,
    name TEXT NOT NULL,
    namespace TEXT,
    UNIQUE (advisory_id, purl)
);

CREATE TABLE IF NOT EXISTS affected_ranges (
    id INTEGER PRIMARY KEY,
    package_id INTEGER NOT NULL REFERENCES packages(id) ON DELETE CASCADE,
    range_type TEXT NOT NULL DEFAULT 'ECOSYSTEM',
    events_json TEXT NOT NULL,
    raw_constraint TEXT
);

CREATE TABLE IF NOT EXISTS advisory_references (
    id INTEGER PRIMARY KEY,
    advisory_id INTEGER NOT NULL REFERENCES advisories(id) ON DELETE CASCADE,
    url TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'WEB',
    UNIQUE (advisory_id, url)
);

CREATE INDEX IF NOT EXISTS idx_cases_cve ON cases(cve_id);
CREATE INDEX IF NOT EXISTS idx_cases_severity ON cases(severity);
CREATE INDEX IF NOT EXISTS idx_advisories_case ON advisories(case_id);
CREATE INDEX IF NOT EXISTS idx_packages_purl ON packages(purl);
"""


def connect(db_path: str | Path) -> sqlite3.Connection:
    path = Path(db_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(path))
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys = ON")
    conn.executescript(SCHEMA)
    return conn


@contextmanager
def session(db_path: str | Path) -> Iterator[sqlite3.Connection]:
    conn = connect(db_path)
    try:
        yield conn
        conn.commit()
    except Exception:
        conn.rollback()
        raise
    finally:
        conn.close()


def dumps(value: object) -> str:
    return json.dumps(value, ensure_ascii=False)
