from __future__ import annotations

from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from app.main import create_app


@pytest.fixture
def client(tmp_path: Path):
    app = create_app(tmp_path / "triage-test.db")
    with TestClient(app) as test_client:
        yield test_client


def create_case(
    client: TestClient,
    title: str,
    source: str,
    external_id: str,
    aliases: list[str],
    assignee: str | None = None,
    description: str = "",
    evidence: list[dict] | None = None,
) -> dict:
    response = client.post(
        "/api/cases",
        json={
            "title": title,
            "summary": f"{title} summary",
            "assignee": assignee,
            "source_record": {
                "source": source,
                "external_id": external_id,
                "title": title,
                "description": description,
                "aliases": aliases,
                "evidence": evidence or [],
            },
        },
    )
    assert response.status_code == 201, response.text
    return response.json()
