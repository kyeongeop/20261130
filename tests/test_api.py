from __future__ import annotations

from fastapi.testclient import TestClient


def test_dashboard_health_and_fixture_cases(client: TestClient) -> None:
    assert client.get("/health").json() == {"status": "ok"}
    page = client.get("/")
    assert page.status_code == 200
    assert "漏洞分诊工作台" in page.text

    cases = client.get("/api/cases").json()
    assert [case["case_no"] for case in cases] == [
        "VUL-2026-001",
        "VUL-2026-002",
        "VUL-2026-003",
    ]
    assert cases[0]["ticket"] is None


def test_sync_all_is_idempotent_and_does_not_echo(client: TestClient) -> None:
    first = client.post("/api/sync")
    assert first.status_code == 200
    actions = {item["case_id"]: item["action"] for item in first.json()["results"]}
    assert actions == {
        "case-001": "linked",
        "case-002": "created",
        "case-003": "created",
    }
    revisions = {
        ticket["ticket_id"]: ticket["revision"]
        for ticket in client.get("/api/tickets").json()
    }

    second = client.post("/api/sync")
    assert second.status_code == 200
    assert {item["action"] for item in second.json()["results"]} == {"in_sync"}
    after = {
        ticket["ticket_id"]: ticket["revision"]
        for ticket in client.get("/api/tickets").json()
    }
    assert after == revisions


def test_case_patch_validates_status_and_empty_values(client: TestClient) -> None:
    invalid_status = client.patch(
        "/api/cases/case-002", json={"status": "not-a-status"}
    )
    assert invalid_status.status_code == 422
    empty_assignee = client.patch(
        "/api/cases/case-002", json={"assignee": None}
    )
    assert empty_assignee.status_code == 422
    absent = client.get("/api/cases/not-found")
    assert absent.status_code == 404
