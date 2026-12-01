from __future__ import annotations

from copy import deepcopy


def test_manual_override_survives_reimport(
    imported_client,
    import_payload,
):
    override = imported_client.put(
        "/api/cases/CVE-2026-1001/assignee",
        json={
            "assignee_id": "bob",
            "reason": "正在处理同一个上游依赖升级",
            "overridden_by": "triage-lead",
        },
    )
    assert override.status_code == 200, override.text
    assert override.json()["assignee_id"] == "bob"
    assert override.json()["assignment_source"] == "manual_override"

    updated_payload = deepcopy(import_payload)
    updated_payload["maintenance"].extend(
        [
            {
                "id": "m-carol-1",
                "person_id": "carol",
                "repository": "checkout-api",
                "package": "requests",
                "action": "fix",
                "occurred_at": "2026-11-30T08:00:00Z",
            },
            {
                "id": "m-carol-2",
                "person_id": "carol",
                "repository": "checkout-api",
                "package": "requests",
                "action": "fix",
                "occurred_at": "2026-11-29T08:00:00Z",
            },
            {
                "id": "m-carol-3",
                "person_id": "carol",
                "repository": "checkout-api",
                "package": "requests",
                "action": "fix",
                "occurred_at": "2026-11-28T08:00:00Z",
            },
        ]
    )
    updated_payload["cases"][0]["assignee_id"] = "carol"

    reimport = imported_client.post("/api/import", json=updated_payload)

    assert reimport.status_code == 200, reimport.text
    assert reimport.json()["manual_overrides_preserved"] == 1

    suggestion = imported_client.get(
        "/api/cases/CVE-2026-1001/suggestion"
    ).json()
    assert suggestion["suggested_assignee"]["assignee_id"] == "carol"
    assert suggestion["manual_override"]["assignee_id"] == "bob"
    assert suggestion["effective_assignee_id"] == "bob"
    assert suggestion["assignment_source"] == "manual_override"

    case = imported_client.get("/api/cases/CVE-2026-1001").json()
    assert case["imported_assignee_id"] == "carol"
    assert case["suggested_assignee_id"] == "carol"
    assert case["assignee_id"] == "bob"
    assert case["assignment_source"] == "manual_override"
    assert case["manual_override"]["reason"] == "正在处理同一个上游依赖升级"


def test_clearing_override_restores_automatic_suggestion(imported_client):
    imported_client.put(
        "/api/cases/CVE-2026-1001/assignee",
        json={"assignee_id": "bob", "reason": "temporary"},
    )

    response = imported_client.delete("/api/cases/CVE-2026-1001/assignee")

    assert response.status_code == 200, response.text
    assert response.json()["assignee_id"] == "alice"
    assert response.json()["assignment_source"] == "automatic_suggestion"
    assert response.json()["manual_override"] is None


def test_override_rejects_unknown_or_inactive_people(imported_client):
    missing = imported_client.put(
        "/api/cases/CVE-2026-1001/assignee",
        json={"assignee_id": "nobody"},
    )
    inactive = imported_client.put(
        "/api/cases/CVE-2026-1001/assignee",
        json={"assignee_id": "grace"},
    )

    assert missing.status_code == 422
    assert inactive.status_code == 422


def test_override_returns_404_for_missing_case(imported_client):
    response = imported_client.put(
        "/api/cases/CVE-NOT-FOUND/assignee",
        json={"assignee_id": "bob"},
    )

    assert response.status_code == 404

