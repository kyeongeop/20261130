from __future__ import annotations

import sqlite3
from collections.abc import Iterator

import pytest
from fastapi.testclient import TestClient

from app.db import connect, init_db
from app.dependencies import get_conn
from app.main import create_app


@pytest.fixture()
def conn(tmp_path) -> Iterator[sqlite3.Connection]:
    connection = connect(tmp_path / "test-triage.db")
    init_db(connection)
    yield connection
    connection.close()


@pytest.fixture()
def client(tmp_path) -> Iterator[TestClient]:
    db_path = tmp_path / "api-triage.db"
    connection = connect(db_path)
    init_db(connection)

    app = create_app()

    def _override_get_conn() -> Iterator[sqlite3.Connection]:
        try:
            yield connection
        finally:
            pass

    app.dependency_overrides[get_conn] = _override_get_conn
    with TestClient(app) as test_client:
        yield test_client
    connection.close()
