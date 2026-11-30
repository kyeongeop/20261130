from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from tests.conftest import FakeClock
from tests.helpers import (
    add_maintainer,
    approve_exception,
    create_exception,
    create_finding,
)


@pytest.mark.parametrize(
    ("patch", "reason", "field"),
    [
        ({"reachable": False}, "reachability_changed", "reachable"),
        ({"package_version": "1.0.1"}, "version_changed", "package_version"),
        (
            {"deployment_scope": "staging"},
            "deployment_scope_changed",
            "deployment_scope",
        ),
    ],
)
def test_condition_change_invalidates_approved_exception(
    client: TestClient,
    clock: FakeClock,
    patch: dict,
    reason: str,
    field: str,
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock)
    approve_exception(client, exception["id"])
    assert client.get("/api/findings/finding-1").json()["false_positive"] is True

    response = client.patch("/api/findings/finding-1", json=patch)
    assert response.status_code == 200, response.text
    body = response.json()
    assert body["false_positive"] is False
    assert body["invalidated_exception_ids"] == [exception["id"]]

    invalidated = client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()
    assert invalidated["status"] == "invalidated"
    assert invalidated["invalidated_reason"] == reason
    assert invalidated["invalidation_details"][0]["field"] == field
    assert invalidated["invalidation_details"][0]["expected"] != (
        invalidated["invalidation_details"][0]["actual"]
    )


def test_pending_exception_is_invalidated_before_approval(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock)

    response = client.patch(
        "/api/findings/finding-1", json={"deployment_scope": "internal"}
    )
    assert response.status_code == 200
    assert response.json()["invalidated_exception_ids"] == [exception["id"]]

    pending = client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()
    assert pending["status"] == "invalidated"
    assert pending["invalidated_reason"] == "deployment_scope_changed"

    approve = client.post(
        f"/api/false-positive-exceptions/{exception['id']}/approve",
        json={"approved_by": "maintainer"},
    )
    assert approve.status_code == 409
    assert approve.json()["code"] == "invalid_state"


def test_noop_finding_update_keeps_exception_approved(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock)
    approve_exception(client, exception["id"])

    response = client.patch(
        "/api/findings/finding-1",
        json={
            "package_version": "1.0.0",
            "reachable": True,
            "deployment_scope": "production",
        },
    )
    assert response.status_code == 200
    assert response.json()["invalidated_exception_ids"] == []
    assert client.get("/api/findings/finding-1").json()["false_positive"] is True


def test_multiple_condition_changes_are_recorded(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock)
    approve_exception(client, exception["id"])

    response = client.patch(
        "/api/findings/finding-1",
        json={"package_version": "2.0.0", "reachable": False},
    )
    assert response.status_code == 200

    invalidated = client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()
    reasons = set(invalidated["invalidated_reason"].split(","))
    assert reasons == {"reachability_changed", "version_changed"}
    assert {item["field"] for item in invalidated["invalidation_details"]} == {
        "reachable",
        "package_version",
    }


def test_invalidation_cancels_open_review_task(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)
    approve_exception(client, exception["id"])
    task = client.get("/api/review-tasks", params={"status": "open"}).json()[0]

    client.patch("/api/findings/finding-1", json={"reachable": False})

    task_after = client.get("/api/review-tasks").json()[0]
    assert task_after["id"] == task["id"]
    assert task_after["status"] == "cancelled"
    assert task_after["cancellation_reason"] == "exception_invalidated"
