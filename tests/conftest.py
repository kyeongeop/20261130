"""Shared pytest fixtures."""

from __future__ import annotations

from pathlib import Path

import pytest
from fastapi.testclient import TestClient


FIXTURE_DIR = Path(__file__).parent / "fixtures"


@pytest.fixture()
def db_path(tmp_path: Path) -> Path:
    return tmp_path / "workbench.db"


@pytest.fixture()
def client(
    db_path: Path, monkeypatch: pytest.MonkeyPatch
) -> TestClient:
    monkeypatch.setenv("VULN_DB_PATH", str(db_path))
    from app.main import app

    return TestClient(app)


@pytest.fixture()
def fixture_paths() -> dict[str, Path]:
    return {
        "osv": FIXTURE_DIR / "osv_advisories.json",
        "nvd": FIXTURE_DIR / "nvd_feed.json",
        "vendor_csv": FIXTURE_DIR / "vendor_advisories.csv",
    }
