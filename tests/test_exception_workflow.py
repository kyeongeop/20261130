from __future__ import annotations

from datetime import timedelta

from fastapi.testclient import TestClient

from tests.conftest import FakeClock
from tests.helpers import (
    add_maintainer,
    approve_exception,
    create_exception,
    create_finding,
)


def test_exception_requires_evidence(client: TestClient, clock: FakeClock) -> None:
    create_finding(client)
    response = client.post(
        "/api/false-positive-exceptions",
        json={
            "finding_id": "finding-1",
            "justification": "No evidence attached.",
            "evidence": [],
            "expires_at": (clock.value + timedelta(days=30)).isoformat(),
            "requested_by": "analyst",
        },
    )
    assert response.status_code == 422


def test_exception_requires_future_expiry(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    response = client.post(
        "/api/false-positive-exceptions",
        json={
            "finding_id": "finding-1",
            "justification": "Expired already.",
            "evidence": [{"kind": "other", "description": "manual review"}],
            "expires_at": clock.value.isoformat(),
            "requested_by": "analyst",
        },
    )
    assert response.status_code == 422
    assert response.json()["code"] == "invalid_expiry"


def test_maintainer_approval_is_required_to_mark_false_positive(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client, maintainer="package-owner")
    exception = create_exception(client, clock)

    finding = client.get("/api/findings/finding-1").json()
    assert finding["false_positive"] is False
    assert exception["status"] == "pending"
    assert exception["conditions"] == {
        "reachable": True,
        "package_version": "1.0.0",
        "deployment_scope": "production",
    }

    denied = client.post(
        f"/api/false-positive-exceptions/{exception['id']}/approve",
        json={"approved_by": "random-user"},
    )
    assert denied.status_code == 403
    assert denied.json()["code"] == "maintainer_required"

    approved = approve_exception(
        client, exception["id"], maintainer="package-owner"
    )
    assert approved["status"] == "approved"
    assert approved["approved_by"] == "package-owner"
    assert len(approved["evidence"]) == 1

    finding = client.get("/api/findings/finding-1").json()
    assert finding["false_positive"] is True
    assert finding["active_exception_id"] == exception["id"]

    events = client.get(
        f"/api/false-positive-exceptions/{exception['id']}/events"
    ).json()
    assert [event["event_type"] for event in events][:2] == [
        "requested",
        "approved",
    ]


def test_duplicate_active_exception_is_rejected(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    create_exception(client, clock)
    duplicate = client.post(
        "/api/false-positive-exceptions",
        json={
            "finding_id": "finding-1",
            "justification": "Another exception.",
            "evidence": [{"kind": "other", "description": "duplicate"}],
            "expires_at": (clock.value + timedelta(days=10)).isoformat(),
            "requested_by": "analyst",
        },
    )
    assert duplicate.status_code == 409
    assert duplicate.json()["code"] == "active_exception_exists"


def test_rejection_does_not_create_false_positive(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock)

    denied = client.post(
        f"/api/false-positive-exceptions/{exception['id']}/reject",
        json={"rejected_by": "not-owner", "note": "No."},
    )
    assert denied.status_code == 403

    rejected = client.post(
        f"/api/false-positive-exceptions/{exception['id']}/reject",
        json={"rejected_by": "maintainer", "note": "Evidence is stale."},
    )
    assert rejected.status_code == 200
    assert rejected.json()["status"] == "rejected"
    assert client.get("/api/findings/finding-1").json()["false_positive"] is False
