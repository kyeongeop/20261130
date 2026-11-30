from __future__ import annotations

from datetime import datetime

from fastapi.testclient import TestClient

from tests.conftest import FakeClock
from tests.helpers import (
    add_maintainer,
    approve_exception,
    create_exception,
    create_finding,
)


def test_review_task_is_created_inside_review_window(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=8)
    approve_exception(client, exception["id"])

    assert client.get("/api/review-tasks").json() == []

    clock.advance(days=2)
    sweep = client.post("/api/maintenance/expiry-sweep")
    assert sweep.status_code == 200, sweep.text
    created = sweep.json()["review_task_ids_created"]
    assert len(created) == 1

    tasks = client.get("/api/review-tasks", params={"status": "open"}).json()
    assert len(tasks) == 1
    task = tasks[0]
    assert task["id"] == created[0]
    assert task["reason"] == "expiring_soon"
    assert task["exception_id"] == exception["id"]
    assert task["assigned_to"] == "analyst"
    assert datetime.fromisoformat(task["due_at"]) == datetime.fromisoformat(
        exception["expires_at"]
    )

    again = client.post("/api/maintenance/expiry-sweep").json()
    assert again["review_task_ids_created"] == []


def test_review_task_can_be_assigned_to_specific_reviewer(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(
        client, clock, expires_in_days=3, review_assignee="security-reviewer"
    )
    approve_exception(client, exception["id"])

    tasks = client.get("/api/review-tasks").json()
    assert tasks[0]["assigned_to"] == "security-reviewer"


def test_expiry_marks_exception_expired_and_disables_suppression(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)
    approve_exception(client, exception["id"])
    task_id = client.get("/api/review-tasks").json()[0]["id"]

    clock.advance(days=4)
    sweep = client.post("/api/maintenance/expiry-sweep").json()
    assert sweep["expired_exception_ids"] == [exception["id"]]
    assert sweep["review_task_ids_created"] == []

    assert client.get("/api/findings/finding-1").json()["false_positive"] is False
    expired = client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()
    assert expired["status"] == "expired"
    assert expired["expired_at"] is not None
    assert expired["approved_by"] == "maintainer"

    tasks = client.get("/api/review-tasks").json()
    assert [task["id"] for task in tasks] == [task_id]
    assert tasks[0]["status"] == "open"


def test_read_endpoints_apply_expiry_without_scheduler(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)
    approve_exception(client, exception["id"])

    clock.advance(days=4)
    detail = client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()
    assert detail["status"] == "expired"
    assert client.get("/api/findings/finding-1").json()["false_positive"] is False
    tasks = client.get("/api/review-tasks").json()
    assert len(tasks) == 1
    assert tasks[0]["status"] == "open"


def test_completed_review_task_is_not_duplicated(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)
    approve_exception(client, exception["id"])
    task = client.get("/api/review-tasks").json()[0]

    completed = client.post(
        f"/api/review-tasks/{task['id']}/complete",
        json={"completed_by": "analyst", "note": "Still a false positive."},
    )
    assert completed.status_code == 200, completed.text
    assert completed.json()["status"] == "completed"

    assert client.post("/api/maintenance/expiry-sweep").json()[
        "review_task_ids_created"
    ] == []
    clock.advance(days=4)
    expired = client.post("/api/maintenance/expiry-sweep").json()
    assert expired["expired_exception_ids"] == [exception["id"]]
    assert len(client.get("/api/review-tasks").json()) == 1


def test_expired_pending_exception_does_not_create_review_task(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)

    clock.advance(days=4)
    sweep = client.post("/api/maintenance/expiry-sweep").json()
    assert sweep["expired_exception_ids"] == [exception["id"]]
    assert client.get("/api/review-tasks").json() == []
    assert client.get(
        f"/api/false-positive-exceptions/{exception['id']}"
    ).json()["status"] == "expired"


def test_expired_exception_allows_a_new_request(
    client: TestClient, clock: FakeClock
) -> None:
    create_finding(client)
    add_maintainer(client)
    first = create_exception(client, clock, expires_in_days=3)
    clock.advance(days=4)
    client.post("/api/maintenance/expiry-sweep")

    replacement = create_exception(client, clock, expires_in_days=10)
    assert replacement["id"] != first["id"]
    assert replacement["status"] == "pending"


def test_review_task_rejects_unknown_or_closed_task(
    client: TestClient, clock: FakeClock
) -> None:
    missing = client.post(
        "/api/review-tasks/does-not-exist/complete",
        json={"completed_by": "analyst"},
    )
    assert missing.status_code == 404

    create_finding(client)
    add_maintainer(client)
    exception = create_exception(client, clock, expires_in_days=3)
    approve_exception(client, exception["id"])
    task = client.get("/api/review-tasks").json()[0]
    assert client.post(
        f"/api/review-tasks/{task['id']}/complete",
        json={"completed_by": "analyst"},
    ).status_code == 200
    duplicate = client.post(
        f"/api/review-tasks/{task['id']}/complete",
        json={"completed_by": "analyst"},
    )
    assert duplicate.status_code == 409
