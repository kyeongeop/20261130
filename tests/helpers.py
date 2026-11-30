from __future__ import annotations

from datetime import timedelta
from typing import Any

from fastapi.testclient import TestClient

from tests.conftest import FakeClock


def create_finding(
    client: TestClient,
    *,
    finding_id: str = "finding-1",
    package: str = "demo-package",
    version: str = "1.0.0",
    reachable: bool = True,
    scope: str = "production",
) -> dict[str, Any]:
    response = client.post(
        "/api/findings",
        json={
            "id": finding_id,
            "vulnerability_id": "CVE-2026-12345",
            "package_name": package,
            "package_version": version,
            "reachable": reachable,
            "deployment_scope": scope,
        },
    )
    assert response.status_code == 201, response.text
    return response.json()


def create_exception(
    client: TestClient,
    clock: FakeClock,
    finding_id: str = "finding-1",
    *,
    expires_in_days: int = 30,
    requested_by: str = "analyst",
    review_assignee: str | None = None,
) -> dict[str, Any]:
    response = client.post(
        "/api/false-positive-exceptions",
        json={
            "finding_id": finding_id,
            "justification": "The vulnerable function is guarded by a feature flag.",
            "evidence": [
                {
                    "kind": "code_reference",
                    "description": "Guard prevents reaching the sink.",
                    "reference": "src/handler.py#L42",
                }
            ],
            "expires_at": (clock.value + timedelta(days=expires_in_days)).isoformat(),
            "requested_by": requested_by,
            "review_assignee": review_assignee,
        },
    )
    assert response.status_code == 201, response.text
    return response.json()


def add_maintainer(
    client: TestClient, package: str = "demo-package", maintainer: str = "maintainer"
) -> None:
    response = client.post(
        f"/api/packages/{package}/maintainers",
        json={"maintainer_id": maintainer},
    )
    assert response.status_code == 201, response.text


def approve_exception(
    client: TestClient,
    exception_id: str,
    maintainer: str = "maintainer",
) -> dict[str, Any]:
    response = client.post(
        f"/api/false-positive-exceptions/{exception_id}/approve",
        json={"approved_by": maintainer, "note": "Evidence reviewed."},
    )
    assert response.status_code == 200, response.text
    return response.json()
