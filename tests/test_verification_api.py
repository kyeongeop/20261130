from __future__ import annotations

import hashlib
from pathlib import Path

from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app
from tests.conftest import create_case


def test_version_evidence_can_prove_patched(client: TestClient) -> None:
    case = create_case(
        client,
        installed_version="1.2.4-1",
        fixed_version="1.2.4-1",
    )

    response = client.post(f"/api/v1/verifications/{case['id']}/evaluate")

    assert response.status_code == 200
    body = response.json()
    assert body["status"] == "assessed"
    assert body["conclusion"] == "patched"
    assert body["assessment"]["evidence"][0]["source"] == "version"


def test_version_evidence_can_prove_unpatched(client: TestClient) -> None:
    case = create_case(
        client,
        installed_version="1.2.3-1",
        vulnerable_below="1.2.4",
    )

    response = client.post(f"/api/v1/verifications/{case['id']}/evaluate")

    assert response.status_code == 200
    assert response.json()["conclusion"] == "unpatched"


def test_fixed_version_shorthand_covers_both_sides(client: TestClient) -> None:
    older = create_case(client, installed_version="1.2.3-1", fixed_version="1.2.4")
    newer = create_case(
        client,
        vulnerability_id="CVE-2026-0002",
        installed_version="1.2.4-1",
        fixed_version="1.2.4",
    )

    older_body = client.post(f"/api/v1/verifications/{older['id']}/evaluate").json()
    newer_body = client.post(f"/api/v1/verifications/{newer['id']}/evaluate").json()

    assert older_body["conclusion"] == "unpatched"
    assert newer_body["conclusion"] == "patched"
    assert len(older_body["version_features"]) == 2


def test_version_regex_feature_can_identify_distro_backport(client: TestClient) -> None:
    case = create_case(
        client,
        installed_version="1.2.3-1+deb12u7",
        patched_version_regex=r"^1\.2\.3-.+\+deb12u[5-9]$",
    )

    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()

    assert body["conclusion"] == "patched"
    assert body["version_features"][0]["kind"] == "regex"


def test_code_marker_overrides_unchanged_vulnerable_version(
    client: TestClient,
    tmp_path: Path,
) -> None:
    marker = tmp_path / "backport-marker.txt"
    marker.write_text("CVE-2026-0001: fixed by debian backport revision 7", encoding="utf-8")
    case = create_case(
        client,
        installed_version="1.2.3-1",
        vulnerable_below="1.2.4",
        artifact_features=[
            {
                "id": "backport-marker",
                "kind": "text",
                "path": str(marker),
                "pattern": "fixed by debian backport",
                "signal": "patched",
            }
        ],
    )

    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()

    assert body["conclusion"] == "patched"
    artifact = next(
        item for item in body["assessment"]["evidence"] if item["source"] == "artifact"
    )
    assert artifact["matched"] is True
    assert artifact["signal"] == "patched"


def test_vulnerable_binary_marker_overrides_fixed_version(
    client: TestClient,
    tmp_path: Path,
) -> None:
    binary = tmp_path / "libdemo.so"
    binary.write_bytes(b"\x7fELF\x00safe-prefix\x00vulnerable_symbol\x00suffix")
    case = create_case(
        client,
        installed_version="9.9.9-1",
        fixed_version="1.2.4",
        artifact_features=[
            {
                "id": "vulnerable-symbol",
                "kind": "binary",
                "path": str(binary),
                "match_mode": "contains",
                "pattern": "vulnerable_symbol",
                "encoding": "latin-1",
                "signal": "vulnerable",
            }
        ],
    )

    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()

    assert body["conclusion"] == "unpatched"
    assert body["assessment"]["evidence"][0]["signal"] == "patched"
    artifact = next(
        item for item in body["assessment"]["evidence"] if item["source"] == "artifact"
    )
    assert artifact["signal"] == "vulnerable"


def test_binary_hex_and_sha256_features(client: TestClient, tmp_path: Path) -> None:
    binary = tmp_path / "artifact.bin"
    binary.write_bytes(bytes.fromhex("00ff10deadbeef00"))
    digest = hashlib.sha256(binary.read_bytes()).hexdigest()
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "hex-marker",
                "kind": "binary",
                "path": str(binary),
                "pattern": "deadbeef",
                "encoding": "hex",
                "signal": "patched",
            },
            {
                "id": "hash",
                "kind": "sha256",
                "path": str(binary),
                "pattern": "0" * 64,
                "signal": "vulnerable",
                "when_missing": "unknown",
            },
        ],
    )

    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()

    assert body["conclusion"] == "patched"
    assert body["assessment"]["evidence"][0]["matched"] is True
    assert body["assessment"]["evidence"][1]["matched"] is False
    assert body["assessment"]["evidence"][1]["observed"] == digest


def test_conflicting_artifact_evidence_is_unknown(
    client: TestClient,
    tmp_path: Path,
) -> None:
    artifact = tmp_path / "mixed.txt"
    artifact.write_text("patched_marker vulnerable_marker", encoding="utf-8")
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "patched",
                "kind": "text",
                "path": str(artifact),
                "pattern": "patched_marker",
                "signal": "patched",
            },
            {
                "id": "vulnerable",
                "kind": "text",
                "path": str(artifact),
                "pattern": "vulnerable_marker",
                "signal": "vulnerable",
            },
        ],
    )

    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()

    assert body["conclusion"] == "unknown"
    assert "Conflicting artifact evidence" in body["assessment"]["rationale"]


def test_missing_feature_and_no_evidence_are_unknown(client: TestClient, tmp_path: Path) -> None:
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "missing-marker",
                "kind": "text",
                "path": str(tmp_path / "not-there"),
                "pattern": "patch",
                "signal": "patched",
            }
        ],
    )
    body = client.post(f"/api/v1/verifications/{case['id']}/evaluate").json()
    assert body["conclusion"] == "unknown"
    assert body["assessment"]["evidence"][0]["decidable"] is False

    empty_case = create_case(client, vulnerability_id="CVE-2026-EMPTY")
    empty_body = client.post(f"/api/v1/verifications/{empty_case['id']}/evaluate").json()
    assert empty_body["conclusion"] == "unknown"


def test_invalid_binary_regex_is_unknown_not_server_error(
    client: TestClient,
    tmp_path: Path,
) -> None:
    artifact = tmp_path / "artifact.bin"
    artifact.write_bytes(b"\x00\xffbroken")
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "bad-binary-regex",
                "kind": "binary",
                "path": str(artifact),
                "match_mode": "regex",
                "pattern": "5b",
                "encoding": "hex",
                "signal": "patched",
            }
        ],
    )

    response = client.post(f"/api/v1/verifications/{case['id']}/evaluate")

    assert response.status_code == 200
    assert response.json()["conclusion"] == "unknown"


def test_list_filters_and_alias_route(client: TestClient) -> None:
    first = create_case(client)
    create_case(client, vulnerability_id="CVE-2026-0002", package_name="other")
    client.post(f"/api/v1/verifications/{first['id']}/evaluate")

    response = client.get(
        "/api/v1/patch-verifications",
        params={"vulnerability_id": "CVE-2026-0001", "status": "assessed"},
    )

    assert response.status_code == 200
    assert response.json()["total"] == 1
    assert response.json()["items"][0]["id"] == first["id"]


def test_database_state_survives_app_restart(database_path: Path) -> None:
    app = create_app(Settings(database_path=database_path))
    with TestClient(app) as first_client:
        case = create_case(first_client)

    second_app = create_app(Settings(database_path=database_path))
    with TestClient(second_app) as second_client:
        response = second_client.get(f"/api/v1/verifications/{case['id']}")

    assert response.status_code == 200
    assert response.json()["id"] == case["id"]


def test_validation_rejects_duplicate_feature_ids(client: TestClient) -> None:
    response = client.post(
        "/api/v1/verifications",
        json={
            "vulnerability_id": "CVE-1",
            "package_name": "demo",
            "installed_version": "1.0",
            "version_features": [
                {"id": "same", "kind": "exact", "value": "1.0", "signal": "vulnerable"}
            ],
            "artifact_features": [
                {
                    "id": "same",
                    "kind": "text",
                    "path": "/tmp/x",
                    "pattern": "x",
                    "signal": "patched",
                }
            ],
        },
    )

    assert response.status_code == 422

