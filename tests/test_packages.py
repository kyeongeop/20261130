from __future__ import annotations

import hashlib
import io
import json
import subprocess
import sys
import zipfile
from pathlib import Path

from fastapi.testclient import TestClient

from tests.conftest import create_case


def _confirmed_case(client: TestClient, marker: Path) -> dict:
    marker.write_text("CVE-2026-0001 patched-by-backport", encoding="utf-8")
    case = create_case(
        client,
        vulnerable_below="2.0.0",
        artifact_features=[
            {
                "id": "backport-marker",
                "kind": "text",
                "path": str(marker),
                "pattern": "patched-by-backport",
                "signal": "patched",
            }
        ],
    )
    evaluated = client.post(f"/api/v1/verifications/{case['id']}/evaluate")
    assert evaluated.status_code == 200
    assert evaluated.json()["conclusion"] == "patched"
    confirmed = client.post(
        f"/api/v1/verifications/{case['id']}/confirm",
        json={
            "conclusion": "patched",
            "confirmed_by": "security-analyst",
            "note": "backport marker reviewed",
        },
    )
    assert confirmed.status_code == 200
    return confirmed.json()


def test_package_requires_manual_confirmation(client: TestClient, tmp_path: Path) -> None:
    marker = tmp_path / "marker"
    marker.write_text("patched-by-backport", encoding="utf-8")
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "marker",
                "kind": "text",
                "path": str(marker),
                "pattern": "patched-by-backport",
                "signal": "patched",
            }
        ],
    )

    before_assessment = client.post(f"/api/v1/verifications/{case['id']}/packages")
    assert before_assessment.status_code == 409
    client.post(f"/api/v1/verifications/{case['id']}/evaluate")
    before_confirmation = client.post(f"/api/v1/verifications/{case['id']}/packages")
    assert before_confirmation.status_code == 409
    assert "manual confirmation" in before_confirmation.json()["detail"]


def test_conclusion_override_requires_note(client: TestClient, tmp_path: Path) -> None:
    marker = tmp_path / "marker"
    marker.write_text("patched-by-backport", encoding="utf-8")
    case = create_case(
        client,
        artifact_features=[
            {
                "id": "marker",
                "kind": "text",
                "path": str(marker),
                "pattern": "patched-by-backport",
                "signal": "patched",
            }
        ],
    )
    client.post(f"/api/v1/verifications/{case['id']}/evaluate")

    rejected = client.post(
        f"/api/v1/verifications/{case['id']}/confirm",
        json={"conclusion": "unknown", "confirmed_by": "analyst"},
    )
    assert rejected.status_code == 409

    accepted = client.post(
        f"/api/v1/verifications/{case['id']}/confirm",
        json={
            "conclusion": "unknown",
            "confirmed_by": "analyst",
            "note": "marker ownership could not be established",
        },
    )
    assert accepted.status_code == 200
    assert accepted.json()["conclusion"] == "unknown"
    assert accepted.json()["assessment"]["conclusion"] == "patched"


def test_generate_download_and_replay_package(
    client: TestClient,
    tmp_path: Path,
) -> None:
    marker = tmp_path / "marker.txt"
    case = _confirmed_case(client, marker)

    response = client.post(f"/api/v1/verifications/{case['id']}/packages")

    assert response.status_code == 201
    package = response.json()
    assert package["sha256"]
    assert package["filename"].endswith(".zip")
    download = client.get(package["download_url"])
    assert download.status_code == 200
    assert download.headers["content-type"] == "application/zip"
    assert download.headers["x-checksum-sha256"] == package["sha256"]
    assert hashlib.sha256(download.content).hexdigest() == package["sha256"]

    package_dir = tmp_path / "package"
    with zipfile.ZipFile(io.BytesIO(download.content)) as archive:
        names = set(archive.namelist())
        archive.extractall(package_dir)
    assert {
        "README.md",
        "SHA256SUMS",
        "assessment.json",
        "confirmation.json",
        "manifest.json",
        "verification_case.json",
        "verifier_versions.py",
        "verify.py",
    } <= names

    manifest = json.loads((package_dir / "manifest.json").read_text(encoding="utf-8"))
    assert manifest["conclusion"] == "patched"
    assert manifest["assessment_conclusion"] == "patched"
    assert manifest["confirmed_by"] == "security-analyst"
    assert manifest["reusable"] is True

    replay = subprocess.run(
        [sys.executable, str(package_dir / "verify.py"), "--verify-package", "--expect", "patched"],
        capture_output=True,
        text=True,
        check=False,
    )
    assert replay.returncode == 0, replay.stderr
    result = json.loads(replay.stdout)
    assert result["conclusion"] == "patched"
    assert result["matches_bundled_conclusion"] is True


def test_replay_package_supports_artifact_path_override(
    client: TestClient,
    tmp_path: Path,
) -> None:
    marker = tmp_path / "original.txt"
    case = _confirmed_case(client, marker)
    package = client.post(f"/api/v1/verifications/{case['id']}/packages").json()
    package_dir = tmp_path / "package"
    with zipfile.ZipFile(io.BytesIO(client.get(package["download_url"]).content)) as archive:
        archive.extractall(package_dir)

    replacement = tmp_path / "other-host" / "marker.txt"
    replacement.parent.mkdir()
    replacement.write_text("patched-by-backport", encoding="utf-8")
    replay = subprocess.run(
        [
            sys.executable,
            str(package_dir / "verify.py"),
            "--artifact",
            f"backport-marker={replacement}",
            "--installed-version",
            "1.0.0-1",
            "--expect",
            "patched",
        ],
        capture_output=True,
        text=True,
        check=False,
    )

    assert replay.returncode == 0, replay.stderr
    assert json.loads(replay.stdout)["conclusion"] == "patched"


def test_package_endpoint_returns_persisted_package(client: TestClient, tmp_path: Path) -> None:
    case = _confirmed_case(client, tmp_path / "marker.txt")
    created = client.post(f"/api/v1/verifications/{case['id']}/packages").json()

    package_response = client.get(f"/api/v1/packages/{created['id']}")
    list_response = client.get(f"/api/v1/verifications/{case['id']}/packages")

    assert package_response.status_code == 200
    assert package_response.json()["sha256"] == created["sha256"]
    assert list_response.status_code == 200
    assert list_response.json()["total"] == 1

