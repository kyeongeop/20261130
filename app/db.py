from __future__ import annotations

import json
import sqlite3
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path
from typing import Iterator


def utc_now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds")


class Database:
    def __init__(self, path: Path) -> None:
        self.path = path

    def connect(self) -> sqlite3.Connection:
        connection = sqlite3.connect(self.path, timeout=10)
        connection.row_factory = sqlite3.Row
        connection.execute("PRAGMA foreign_keys = ON")
        connection.execute("PRAGMA busy_timeout = 10000")
        return connection

    @contextmanager
    def read(self) -> Iterator[sqlite3.Connection]:
        connection = self.connect()
        try:
            yield connection
        finally:
            connection.close()

    @contextmanager
    def transaction(self) -> Iterator[sqlite3.Connection]:
        connection = self.connect()
        try:
            connection.execute("BEGIN IMMEDIATE")
            yield connection
            connection.commit()
        except Exception:
            connection.rollback()
            raise
        finally:
            connection.close()

    def initialize(self, fixture_dir: Path | None = None) -> None:
        self.path.parent.mkdir(parents=True, exist_ok=True)
        schema = Path(__file__).with_name("schema.sql").read_text(encoding="utf-8")
        with self.read() as connection:
            connection.executescript(schema)
        if fixture_dir:
            self._seed(fixture_dir)

    def _seed(self, fixture_dir: Path) -> None:
        cases_file = fixture_dir / "cases.json"
        tickets_file = fixture_dir / "remote_tickets.json"
        now = utc_now()
        with self.transaction() as connection:
            if cases_file.exists() and self._is_empty(connection, "cases"):
                cases = json.loads(cases_file.read_text(encoding="utf-8"))
                connection.executemany(
                    """
                    INSERT INTO cases (
                        id, case_no, title, assignee, due_date, status,
                        evidence_id, local_revision, created_at, updated_at
                    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    [
                        (
                            item["id"],
                            item["case_no"],
                            item["title"],
                            item["assignee"],
                            item.get("due_date"),
                            item["status"],
                            item["evidence_id"],
                            item.get("local_revision", 1),
                            item.get("created_at", now),
                            item.get("updated_at", now),
                        )
                        for item in cases
                    ],
                )
            if tickets_file.exists() and self._is_empty(connection, "remote_tickets"):
                tickets = json.loads(tickets_file.read_text(encoding="utf-8"))
                connection.executemany(
                    """
                    INSERT INTO remote_tickets (
                        ticket_id, case_no, title, owner, deadline, status,
                        evidence_number, revision, updated_at
                    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    [
                        (
                            item["ticket_id"],
                            item.get("case_no"),
                            item["title"],
                            item["owner"],
                            item.get("deadline"),
                            item["status"],
                            item["evidence_number"],
                            item.get("revision", 1),
                            item.get("updated_at", now),
                        )
                        for item in tickets
                    ],
                )

    @staticmethod
    def _is_empty(connection: sqlite3.Connection, table: str) -> bool:
        row = connection.execute(f"SELECT 1 FROM {table} LIMIT 1").fetchone()
        return row is None
