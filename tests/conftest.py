from __future__ import annotations

from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from app.config import REPO_ROOT
from app.main import create_app


@pytest.fixture
def client(tmp_path: Path):
    app = create_app(tmp_path / "triage.db", REPO_ROOT / "fixtures")
    with TestClient(app) as test_client:
        yield test_client


@pytest.fixture
def synced_case(client: TestClient) -> dict:
    response = client.post("/api/cases/case-002/sync")
    assert response.status_code == 200, response.text
    assert response.json()["action"] == "created"
    return client.get("/api/cases/case-002").json()
