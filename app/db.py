from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path
from uuid import uuid4

SCHEMA = """
CREATE TABLE IF NOT EXISTS findings (
    id TEXT PRIMARY KEY,
    vulnerability_id TEXT NOT NULL,
    package_name TEXT NOT NULL,
    package_version TEXT NOT NULL,
    reachable INTEGER NOT NULL CHECK (reachable IN (0, 1)),
    deployment_scope TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS package_maintainers (
    package_name TEXT NOT NULL,
    maintainer_id TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (package_name, maintainer_id)
);

CREATE TABLE IF NOT EXISTS false_positive_exceptions (
    id TEXT PRIMARY KEY,
    finding_id TEXT NOT NULL REFERENCES findings(id),
    status TEXT NOT NULL CHECK (
        status IN ('pending', 'approved', 'rejected', 'expired', 'invalidated')
    ),
    justification TEXT NOT NULL,
    evidence_json TEXT NOT NULL,
    condition_reachable INTEGER NOT NULL CHECK (condition_reachable IN (0, 1)),
    condition_package_version TEXT NOT NULL,
    condition_deployment_scope TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    requested_at TEXT NOT NULL,
    review_assignee TEXT,
    approved_by TEXT,
    approved_at TEXT,
    rejected_by TEXT,
    rejected_at TEXT,
    decision_note TEXT,
    expired_at TEXT,
    invalidated_at TEXT,
    invalidated_reason TEXT,
    invalidation_details_json TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_fpe_active_per_finding
    ON false_positive_exceptions(finding_id)
    WHERE status IN ('pending', 'approved');

CREATE INDEX IF NOT EXISTS ix_fpe_status_expiry
    ON false_positive_exceptions(status, expires_at);

CREATE TABLE IF NOT EXISTS review_tasks (
    id TEXT PRIMARY KEY,
    exception_id TEXT NOT NULL REFERENCES false_positive_exceptions(id),
    finding_id TEXT NOT NULL REFERENCES findings(id),
    reason TEXT NOT NULL CHECK (reason IN ('expiring_soon', 'expired')),
    status TEXT NOT NULL CHECK (status IN ('open', 'completed', 'cancelled')),
    assigned_to TEXT,
    due_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    completed_at TEXT,
    completed_by TEXT,
    completion_note TEXT,
    cancelled_at TEXT,
    cancellation_reason TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_review_task_open_per_exception
    ON review_tasks(exception_id)
    WHERE status = 'open';

CREATE INDEX IF NOT EXISTS ix_review_tasks_status_due
    ON review_tasks(status, due_at);

CREATE TABLE IF NOT EXISTS exception_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exception_id TEXT NOT NULL REFERENCES false_positive_exceptions(id),
    event_type TEXT NOT NULL,
    actor TEXT,
    details_json TEXT,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS ix_exception_events_exception
    ON exception_events(exception_id, id);
"""


class Database:
    def __init__(self, path: Path | str) -> None:
        raw_path = str(path)
        self.is_memory = raw_path == ":memory:"
        self.path = Path(raw_path)
        self._memory_uri: str | None = None
        self._memory_keeper: sqlite3.Connection | None = None
        if self.is_memory:
            self._memory_uri = (
                f"file:triage_{uuid4().hex}?mode=memory&cache=shared"
            )
            self._memory_keeper = sqlite3.connect(
                self._memory_uri,
                uri=True,
                check_same_thread=False,
            )

    def initialize(self) -> None:
        if not self.is_memory:
            self.path.parent.mkdir(parents=True, exist_ok=True)
        with self.connection() as conn:
            conn.executescript(SCHEMA)

    @contextmanager
    def connection(self) -> Iterator[sqlite3.Connection]:
        conn = sqlite3.connect(
            self._memory_uri if self.is_memory else str(self.path),
            uri=self.is_memory,
            timeout=10,
            check_same_thread=False,
        )
        conn.row_factory = sqlite3.Row
        conn.execute("PRAGMA foreign_keys = ON")
        try:
            yield conn
            conn.commit()
        except Exception:
            conn.rollback()
            raise
        finally:
            conn.close()
