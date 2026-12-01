from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from app import main as web_main
from tests.conftest import FIXTURES, VULN_MANIFEST


@pytest.fixture()
def client(tmp_path, monkeypatch) -> TestClient:
    monkeypatch.setattr(web_main, "DB_PATH", str(tmp_path / "api-triage.db"))
    return TestClient(web_main.app)


def test_health(client: TestClient) -> None:
    response = client.get("/health")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


def test_full_workflow_via_api(client: TestClient) -> None:
    response = client.post(
        "/analyses",
        json={
            "source_root": str(FIXTURES),
            "vulnerability_manifest": str(VULN_MANIFEST),
        },
    )
    assert response.status_code == 201
    report = response.json()
    assert len(report["results"]) == 4

    listing = client.get("/triage-results")
    assert listing.status_code == 200
    assert len(listing.json()) == 4

    filtered = client.get("/triage-results", params={"verdict": "reachable"})
    assert [row["vuln_id"] for row in filtered.json()] == ["CVE-2026-1001"]

    detail = client.get("/triage-results/CVE-2026-1001")
    assert detail.status_code == 200
    assert detail.json()["verdict"] == "reachable"


def test_missing_result_returns_404(client: TestClient) -> None:
    client.post(
        "/analyses",
        json={
            "source_root": str(FIXTURES),
            "vulnerability_manifest": str(VULN_MANIFEST),
        },
    )
    response = client.get("/triage-results/NO-SUCH-CVE")
    assert response.status_code == 404


def test_bad_source_root_returns_400(client: TestClient) -> None:
    response = client.post(
        "/analyses",
        json={
            "source_root": str(FIXTURES / "does-not-exist"),
            "vulnerability_manifest": str(VULN_MANIFEST),
        },
    )
    assert response.status_code == 400
