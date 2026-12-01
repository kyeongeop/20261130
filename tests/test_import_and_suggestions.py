from __future__ import annotations

from copy import deepcopy


def test_import_returns_counts_and_is_idempotent(
    client,
    import_payload,
):
    first = client.post("/api/import", json=deepcopy(import_payload))
    second = client.post("/api/import", json=deepcopy(import_payload))

    assert first.status_code == 200, first.text
    assert second.status_code == 200, second.text
    assert first.json()["cases_upserted"] == 5
    assert first.json()["manual_overrides_preserved"] == 0
    assert len(client.get("/api/cases").json()) == 5


def test_suggestion_includes_profile_reasons_and_alternatives(imported_client):
    response = imported_client.get("/api/cases/CVE-2026-1001/suggestion")

    assert response.status_code == 200, response.text
    body = response.json()
    assert body["suggested_assignee"]["assignee_id"] == "alice"
    assert body["assignee_id"] == "alice"
    assert body["assignment_source"] == "automatic_suggestion"
    assert body["alternatives"]

    reasons = " ".join(body["reasons"])
    assert "platform" in reasons
    assert "requests" in reasons
    assert "checkout-api" in reasons
    assert all(
        alternative["assignee_id"] != "alice"
        for alternative in body["alternatives"]
    )


def test_suggestion_uses_team_and_repository_for_other_cases(imported_client):
    lodash = imported_client.get(
        "/api/cases/CVE-2026-1002/suggestion"
    ).json()
    payments = imported_client.get(
        "/api/cases/CVE-2026-1004/suggestion"
    ).json()
    crypto = imported_client.get(
        "/api/cases/CVE-2026-1005/suggestion"
    ).json()

    assert lodash["suggested_assignee"]["assignee_id"] == "erin"
    assert payments["suggested_assignee"]["assignee_id"] == "dave"
    assert crypto["suggested_assignee"]["assignee_id"] == "carol"
    assert lodash["suggested_assignee"]["score"] > 0
    assert payments["suggested_assignee"]["score"] > 0
    assert crypto["suggested_assignee"]["score"] > 0


def test_case_list_exposes_suggested_assignee(imported_client):
    cases = imported_client.get("/api/cases").json()
    case = next(item for item in cases if item["id"] == "CVE-2026-1001")

    assert case["suggested_assignee_id"] == "alice"
    assert case["assignee_id"] == "alice"
    assert case["assignment_source"] == "automatic_suggestion"

