from __future__ import annotations

from fastapi.testclient import TestClient


def test_field_mapping_and_first_sync_creates_ticket(client: TestClient) -> None:
    mapping = client.get("/api/field-mapping").json()
    assert mapping["local_to_remote"] == {
        "assignee": "owner",
        "due_date": "deadline",
        "status": "status",
        "evidence_id": "evidence_number",
    }

    result = client.post("/api/cases/case-002/sync")
    assert result.status_code == 200
    body = result.json()
    assert body["action"] == "created"
    assert body["ticket_id"] == "TKT-VUL-2026-002"

    ticket = client.get(f"/api/tickets/{body['ticket_id']}").json()
    assert ticket["owner"] == "李娜"
    assert ticket["deadline"] == "2026-12-15"
    assert ticket["status"] == "triaged"
    assert ticket["evidence_number"] == "EVD-2026-002"


def test_existing_equal_ticket_is_linked_without_echo(
    client: TestClient,
) -> None:
    result = client.post("/api/cases/case-001/sync").json()
    assert result["action"] == "linked"
    assert result["remote_revision"] == 7

    ticket = client.get("/api/tickets/TKT-2026-1001").json()
    assert ticket["revision"] == 7


def test_local_update_pushes_once_and_next_sync_is_noop(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    patch = {
        "assignee": "陈晨",
        "due_date": "2026-12-18",
        "status": "in_progress",
        "evidence_id": "EVD-2026-002-B",
    }
    assert client.patch("/api/cases/case-002", json=patch).status_code == 200

    pushed = client.post("/api/cases/case-002/sync").json()
    assert pushed["action"] == "pushed"
    assert set(pushed["changed_fields"]) == set(patch)

    ticket = client.get(f"/api/tickets/{ticket_id}").json()
    assert ticket["owner"] == "陈晨"
    assert ticket["deadline"] == "2026-12-18"
    assert ticket["evidence_number"] == "EVD-2026-002-B"
    revision_after_push = ticket["revision"]

    second = client.post("/api/cases/case-002/sync").json()
    assert second["action"] == "in_sync"
    assert client.get(f"/api/tickets/{ticket_id}").json()["revision"] == revision_after_push


def test_remote_update_pulls_without_writing_back(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    remote_patch = {
        "owner": "赵敏",
        "deadline": "2026-12-22",
        "status": "resolved",
        "evidence_number": "EVD-REMOTE-002",
        "actor": "remote-operator",
    }
    response = client.patch(f"/api/tickets/{ticket_id}", json=remote_patch)
    assert response.status_code == 200
    revision_after_remote = response.json()["revision"]
    assert client.get("/api/cases/case-002").json()["assignee"] == "李娜"

    pulled = client.post("/api/cases/case-002/sync").json()
    assert pulled["action"] == "pulled"
    case = client.get("/api/cases/case-002").json()
    assert case["assignee"] == "赵敏"
    assert case["due_date"] == "2026-12-22"
    assert case["status"] == "resolved"
    assert case["evidence_id"] == "EVD-REMOTE-002"

    second = client.post("/api/cases/case-002/sync").json()
    assert second["action"] == "in_sync"
    ticket = client.get(f"/api/tickets/{ticket_id}").json()
    assert ticket["revision"] == revision_after_remote
    assert ticket["owner"] == "赵敏"
