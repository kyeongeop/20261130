from __future__ import annotations

from fastapi.testclient import TestClient


def _open_conflict(
    client: TestClient, synced_case: dict
) -> tuple[dict, int, int]:
    ticket_id = synced_case["ticket"]["ticket_id"]
    local_patch = {"assignee": "本地负责人"}
    remote_patch = {"owner": "远端负责人", "actor": "remote-operator"}
    assert client.patch("/api/cases/case-002", json=local_patch).status_code == 200
    remote_response = client.patch(f"/api/tickets/{ticket_id}", json=remote_patch)
    assert remote_response.status_code == 200
    remote_revision = remote_response.json()["revision"]

    result = client.post("/api/cases/case-002/sync")
    assert result.status_code == 200
    body = result.json()
    assert body["action"] == "conflict"
    conflict = body["conflict"]
    assert conflict["local_snapshot"]["assignee"] == "本地负责人"
    assert conflict["remote_snapshot"]["assignee"] == "远端负责人"
    assert conflict["conflicting_fields"] == ["assignee"]
    return conflict, body["remote_revision"], remote_revision


def test_conflict_preserves_both_versions_and_stops_loop(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    conflict, result_revision, remote_revision = _open_conflict(
        client, synced_case
    )
    assert result_revision == remote_revision
    assert client.get("/api/cases/case-002").json()["assignee"] == "本地负责人"
    assert client.get(f"/api/tickets/{ticket_id}").json()["owner"] == "远端负责人"

    repeat = client.post("/api/cases/case-002/sync").json()
    assert repeat["action"] == "conflict_open"
    assert repeat["remote_revision"] == remote_revision
    assert len(client.get("/api/conflicts?status=open").json()) == 1

    history = client.get("/api/conflicts?status=all").json()
    assert len(history) == 1
    assert history[0]["id"] == conflict["id"]
    assert history[0]["local_snapshot"] == conflict["local_snapshot"]
    assert history[0]["remote_snapshot"] == conflict["remote_snapshot"]


def test_manual_merge_updates_both_sides_then_converges(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    conflict, _, remote_revision = _open_conflict(client, synced_case)
    merged_values = {
        "assignee": "合并后负责人",
        "due_date": "2026-12-24",
        "status": "in_progress",
        "evidence_id": "EVD-MERGED-002",
    }

    response = client.post(
        f"/api/conflicts/{conflict['id']}/resolve",
        json={"strategy": "local", "values": merged_values},
    )
    assert response.status_code == 200, response.text
    resolved = response.json()
    assert resolved["status"] == "resolved"
    assert resolved["local_snapshot"]["assignee"] == "本地负责人"
    assert resolved["remote_snapshot"]["assignee"] == "远端负责人"
    assert resolved["resolution"] == merged_values

    case = client.get("/api/cases/case-002").json()
    ticket = client.get(f"/api/tickets/{ticket_id}").json()
    assert case["assignee"] == ticket["owner"] == merged_values["assignee"]
    assert case["due_date"] == ticket["deadline"] == merged_values["due_date"]
    assert case["evidence_id"] == ticket["evidence_number"]
    revision_after_merge = ticket["revision"]
    assert revision_after_merge == remote_revision + 1

    converged = client.post("/api/cases/case-002/sync").json()
    assert converged["action"] == "in_sync"
    assert client.get(f"/api/tickets/{ticket_id}").json()["revision"] == revision_after_merge
    duplicate = client.post(
        f"/api/conflicts/{conflict['id']}/resolve",
        json={"strategy": "remote"},
    )
    assert duplicate.status_code == 409


def test_disjoint_changes_merge_without_conflict(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    client.patch("/api/cases/case-002", json={"assignee": "本地新负责人"})
    remote = client.patch(
        f"/api/tickets/{ticket_id}",
        json={"deadline": "2026-12-28", "actor": "remote-operator"},
    )
    remote_revision = remote.json()["revision"]

    result = client.post("/api/cases/case-002/sync").json()
    assert result["action"] == "merged"
    assert result["changed_fields"] == ["assignee", "due_date"]
    assert client.get("/api/conflicts?status=open").json() == []
    case = client.get("/api/cases/case-002").json()
    ticket = client.get(f"/api/tickets/{ticket_id}").json()
    assert case["assignee"] == ticket["owner"] == "本地新负责人"
    assert case["due_date"] == ticket["deadline"] == "2026-12-28"
    assert ticket["revision"] == remote_revision + 1

    assert client.post("/api/cases/case-002/sync").json()["action"] == "in_sync"
    assert client.get(f"/api/tickets/{ticket_id}").json()["revision"] == remote_revision + 1


def test_same_value_change_converges_without_rewrite(
    client: TestClient, synced_case: dict
) -> None:
    ticket_id = synced_case["ticket"]["ticket_id"]
    client.patch("/api/cases/case-002", json={"assignee": "共同负责人"})
    remote = client.patch(
        f"/api/tickets/{ticket_id}",
        json={"owner": "共同负责人", "actor": "remote-operator"},
    )
    remote_revision = remote.json()["revision"]

    result = client.post("/api/cases/case-002/sync").json()
    assert result["action"] == "merged"
    assert client.get(f"/api/tickets/{ticket_id}").json()["revision"] == remote_revision
    assert client.post("/api/cases/case-002/sync").json()["action"] == "in_sync"


def test_manual_merge_rejects_null_required_field(
    client: TestClient, synced_case: dict
) -> None:
    conflict, _, _ = _open_conflict(client, synced_case)
    response = client.post(
        f"/api/conflicts/{conflict['id']}/resolve",
        json={"values": {"assignee": None}},
    )
    assert response.status_code == 422
    assert conflict["id"] == client.get(
        "/api/conflicts?status=open"
    ).json()[0]["id"]


def test_existing_remote_ticket_with_different_values_starts_conflict(
    client: TestClient,
) -> None:
    database = client.app.state.database
    with database.transaction() as connection:
        connection.execute(
            """
            INSERT INTO remote_tickets (
                ticket_id, case_no, title, owner, deadline, status,
                evidence_number, revision, updated_at
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                "TKT-EXISTING-003",
                "VUL-2026-003",
                "管理后台越权访问",
                "远端已有负责人",
                "2026-12-20",
                "assigned",
                "EVD-2026-003",
                4,
                "2026-11-29T01:00:00.000+00:00",
            ),
        )

    result = client.post("/api/cases/case-003/sync").json()
    assert result["action"] == "conflict"
    assert result["conflict"]["conflicting_fields"] == ["assignee"]
    assert client.get("/api/cases/case-003").json()["assignee"] == "王强"
    assert (
        client.get("/api/tickets/TKT-EXISTING-003").json()["owner"]
        == "远端已有负责人"
    )
    repeat = client.post("/api/cases/case-003/sync").json()
    assert repeat["action"] == "conflict_open"
    assert len(client.get("/api/conflicts?status=all").json()) == 1
