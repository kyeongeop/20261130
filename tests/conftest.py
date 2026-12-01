from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from app.db import connect, init_db, seed_demo_data
from app.main import create_app


@pytest.fixture()
def conn():
    connection = connect(":memory:")
    init_db(connection)
    seed_demo_data(connection)
    yield connection
    connection.close()


@pytest.fixture()
def client(tmp_path):
    app = create_app(db_path=tmp_path / "test.db", seed=True)
    with TestClient(app) as test_client:
        yield test_client
