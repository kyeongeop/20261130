from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path

SCHEMA = """
CREATE TABLE IF NOT EXISTS verifications (
    id TEXT PRIMARY KEY,
    vulnerability_id TEXT NOT NULL,
    package_name TEXT NOT NULL,
    distro TEXT NOT NULL DEFAULT '',
    installed_version TEXT NOT NULL,
    version_features TEXT NOT NULL,
    artifact_features TEXT NOT NULL,
    status TEXT NOT NULL,
    assessment TEXT,
    conclusion TEXT NOT NULL,
    confirmed_conclusion TEXT,
    confirmed_by TEXT,
    confirmation_note TEXT,
    confirmed_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_verifications_vulnerability
    ON verifications(vulnerability_id);
CREATE INDEX IF NOT EXISTS idx_verifications_package
    ON verifications(package_name);

CREATE TABLE IF NOT EXISTS verification_packages (
    id TEXT PRIMARY KEY,
    verification_id TEXT NOT NULL,
    filename TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    content BLOB NOT NULL,
    created_at TEXT NOT NULL,
    FOREIGN KEY (verification_id) REFERENCES verifications(id)
);

CREATE INDEX IF NOT EXISTS idx_packages_verification
    ON verification_packages(verification_id);
"""


class Database:
    def __init__(self, path: Path | str) -> None:
        self.path = Path(path)

    def initialize(self) -> None:
        self.path.parent.mkdir(parents=True, exist_ok=True)
        with self.connect() as connection:
            connection.executescript(SCHEMA)

    def connect(self) -> sqlite3.Connection:
        connection = sqlite3.connect(self.path, timeout=10)
        connection.row_factory = sqlite3.Row
        connection.execute("PRAGMA foreign_keys = ON")
        connection.execute("PRAGMA journal_mode = WAL")
        return connection

    @contextmanager
    def session(self) -> Iterator[sqlite3.Connection]:
        connection = self.connect()
        try:
            yield connection
            connection.commit()
        except Exception:
            connection.rollback()
            raise
        finally:
            connection.close()

