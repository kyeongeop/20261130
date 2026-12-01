"""SQLite persistence for the triage workbench."""

from __future__ import annotations

import json
import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path

SCHEMA = """
CREATE TABLE IF NOT EXISTS vulnerabilities (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    key TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('critical', 'high', 'medium', 'low')),
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'pending_review', 'closed')),
    summary TEXT NOT NULL DEFAULT '',
    assignee TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    closed_at TEXT
);

CREATE TABLE IF NOT EXISTS remediation_evidence (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    vulnerability_id INTEGER NOT NULL
        REFERENCES vulnerabilities(id) ON DELETE CASCADE,
    kind TEXT NOT NULL
        CHECK (kind IN ('commit', 'regression_test', 'release_version', 'verifier')),
    reference TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_evidence_vulnerability
    ON remediation_evidence(vulnerability_id, id);

CREATE TABLE IF NOT EXISTS closure_reviews (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    vulnerability_id INTEGER NOT NULL
        REFERENCES vulnerabilities(id) ON DELETE CASCADE,
    outcome TEXT NOT NULL CHECK (outcome IN ('pending_review', 'closed')),
    missing_kinds TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_reviews_vulnerability
    ON closure_reviews(vulnerability_id, id DESC);
"""


class Database:
    """Small connection factory that keeps each request's transaction isolated."""

    def __init__(self, path: Path, fixtures_path: Path | None = None) -> None:
        self.path = path
        self.fixtures_path = fixtures_path

    @contextmanager
    def session(self) -> Iterator[sqlite3.Connection]:
        connection = sqlite3.connect(self.path)
        connection.row_factory = sqlite3.Row
        connection.execute("PRAGMA foreign_keys = ON")
        try:
            yield connection
            connection.commit()
        except Exception:
            connection.rollback()
            raise
        finally:
            connection.close()

    def initialize(self) -> None:
        self.path.parent.mkdir(parents=True, exist_ok=True)
        with self.session() as connection:
            connection.executescript(SCHEMA)
            count = connection.execute("SELECT COUNT(*) FROM vulnerabilities").fetchone()[0]
            if count == 0 and self.fixtures_path is not None:
                self._seed(connection, self.fixtures_path)

    def _seed(self, connection: sqlite3.Connection, fixtures_path: Path) -> None:
        fixtures = json.loads(fixtures_path.read_text(encoding="utf-8"))
        for item in fixtures:
            evidence = item.get("evidence", [])
            last_evidence_at = max(
                (entry.get("created_at", item["created_at"]) for entry in evidence),
                default=item["created_at"],
            )
            updated_at = item.get("closed_at") or last_evidence_at
            cursor = connection.execute(
                """
                INSERT INTO vulnerabilities
                    (key, title, severity, status, summary, assignee,
                     created_at, updated_at, closed_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    item["key"],
                    item["title"],
                    item["severity"],
                    item["status"],
                    item.get("summary", ""),
                    item.get("assignee", ""),
                    item["created_at"],
                    updated_at,
                    item.get("closed_at"),
                ),
            )
            for entry in evidence:
                connection.execute(
                    """
                    INSERT INTO remediation_evidence
                        (vulnerability_id, kind, reference, detail, created_at)
                    VALUES (?, ?, ?, ?, ?)
                    """,
                    (
                        cursor.lastrowid,
                        entry["kind"],
                        entry["reference"],
                        entry.get("detail", ""),
                        entry["created_at"],
                    ),
                )
