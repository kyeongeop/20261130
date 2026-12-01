from __future__ import annotations

from collections.abc import Iterator
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app


@pytest.fixture
def database_path(tmp_path: Path) -> Path:
    return tmp_path / "verification.db"


@pytest.fixture
def client(database_path: Path) -> Iterator[TestClient]:
    app = create_app(Settings(database_path=database_path))
    with TestClient(app) as test_client:
        yield test_client


def create_case(client: TestClient, **overrides):
    payload = {
        "vulnerability_id": "CVE-2026-0001",
        "package_name": "demo",
        "installed_version": "1.0.0-1",
        "distro": "debian",
    }
    payload.update(overrides)
    response = client.post("/api/v1/verifications", json=payload)
    assert response.status_code == 201, response.text
    return response.json()

