from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from app.main import create_app

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "fixtures" / "vulnerabilities.json"


@pytest.fixture
def app(tmp_path: Path):
    return create_app(tmp_path / "triage-test.db", FIXTURES)


@pytest.fixture
def db_path(app) -> Path:
    app.state.db.initialize()
    return app.state.db.path


@pytest.fixture
def client(app, db_path: Path) -> Iterator[TestClient]:
    del db_path
    with TestClient(app) as test_client:
        yield test_client


@pytest.fixture
def query(db_path: Path):
    def run(sql: str, parameters: tuple = ()) -> list[sqlite3.Row]:
        with sqlite3.connect(db_path) as connection:
            connection.row_factory = sqlite3.Row
            return connection.execute(sql, parameters).fetchall()

    return run

