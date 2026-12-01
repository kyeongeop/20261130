from __future__ import annotations

import sqlite3
from pathlib import Path


SCHEMA = """
CREATE TABLE IF NOT EXISTS people (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    email TEXT,
    team TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS repositories (
    name TEXT PRIMARY KEY,
    owning_team TEXT NOT NULL,
    packages_json TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cases (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL DEFAULT '',
    package TEXT NOT NULL,
    repository TEXT NOT NULL,
    owning_team TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open',
    imported_assignee_id TEXT REFERENCES people(id),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS maintenance_records (
    record_key TEXT PRIMARY KEY,
    person_id TEXT NOT NULL REFERENCES people(id),
    repository TEXT NOT NULL,
    package TEXT NOT NULL,
    action TEXT NOT NULL DEFAULT 'maintenance',
    occurred_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_maintenance_person
    ON maintenance_records(person_id);
CREATE INDEX IF NOT EXISTS idx_maintenance_package
    ON maintenance_records(package);
CREATE INDEX IF NOT EXISTS idx_maintenance_repository
    ON maintenance_records(repository);

CREATE TABLE IF NOT EXISTS assignment_overrides (
    case_id TEXT PRIMARY KEY REFERENCES cases(id) ON DELETE CASCADE,
    assignee_id TEXT NOT NULL REFERENCES people(id),
    reason TEXT,
    overridden_by TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS assignee_suggestions (
    case_id TEXT PRIMARY KEY REFERENCES cases(id) ON DELETE CASCADE,
    primary_assignee_id TEXT REFERENCES people(id),
    primary_score REAL,
    primary_reasons_json TEXT NOT NULL DEFAULT '[]',
    alternatives_json TEXT NOT NULL DEFAULT '[]',
    generated_at TEXT NOT NULL
);
"""


def connect(db_path: str | Path) -> sqlite3.Connection:
    path = Path(db_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    connection = sqlite3.connect(path, timeout=10)
    connection.row_factory = sqlite3.Row
    connection.execute("PRAGMA foreign_keys = ON")
    connection.execute("PRAGMA journal_mode = WAL")
    return connection


def init_db(db_path: str | Path) -> None:
    with connect(db_path) as connection:
        connection.executescript(SCHEMA)

