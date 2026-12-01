"""FastAPI 路由层冒烟测试."""

from __future__ import annotations


def test_full_wizard_flow_via_api(client):
    preview = client.post(
        "/bulk-triage/preview",
        json={
            "filter": {"product": "gateway"},
            "changes": {"assignee": "frank"},
        },
    )
    assert preview.status_code == 200
    body = preview.json()
    assert body["matched_count"] == 3
    assert body["change_count"] == 3

    commit = client.post(
        "/bulk-triage/commit",
        json={
            "filter": {"product": "gateway"},
            "changes": {"assignee": "frank"},
            "expected_versions": body["case_versions"],
        },
    )
    assert commit.status_code == 200
    committed = commit.json()
    assert len(committed["applied"]) == 3
    assert committed["failed"] == []

    batches = client.get("/batches")
    assert batches.status_code == 200
    assert batches.json()[0]["id"] == committed["batch_id"]

    detail = client.get(f"/batches/{committed['batch_id']}")
    assert detail.status_code == 200
    assert len(detail.json()["items"]) == 3

    undo = client.post(f"/batches/{committed['batch_id']}/undo")
    assert undo.status_code == 200
    assert undo.json()["status"] == "undone"

    cases = client.get("/cases", params={"product": "gateway"})
    assert {c["id"] for c in cases.json() if c["assignee"] == "frank"} == set()


def test_commit_rejects_empty_changes(client):
    response = client.post(
        "/bulk-triage/commit",
        json={"filter": {"product": "gateway"}, "changes": {}},
    )
    assert response.status_code == 422


def test_undo_unknown_batch_returns_404(client):
    assert client.post("/batches/9999/undo").status_code == 404
    assert client.get("/batches/9999").status_code == 404
