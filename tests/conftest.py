from __future__ import annotations

import json
from copy import deepcopy
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from app.main import create_app


PROJECT_ROOT = Path(__file__).resolve().parents[1]
FIXTURE_PATH = PROJECT_ROOT / "fixtures" / "triage_import.json"


@pytest.fixture
def import_payload() -> dict:
    return json.loads(FIXTURE_PATH.read_text(encoding="utf-8"))


@pytest.fixture
def client(tmp_path):
    app = create_app(tmp_path / "triage.db")
    with TestClient(app) as test_client:
        yield test_client


@pytest.fixture
def imported_client(client, import_payload):
    response = client.post("/api/import", json=deepcopy(import_payload))
    assert response.status_code == 200, response.text
    return client

