from __future__ import annotations

import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent.parent
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

FIXTURES = ROOT / "tests" / "fixtures"
SAMPLE_SHOP = FIXTURES / "sample_shop"
VULN_MANIFEST = ROOT / "examples" / "vulnerabilities.json"
ENTRY_MANIFEST = ROOT / "examples" / "entries.json"


@pytest.fixture()
def db_path(tmp_path: Path) -> Path:
    return tmp_path / "triage.db"


@pytest.fixture()
def analysis_report(db_path: Path) -> dict:
    from app.analyzer.service import analyze

    return analyze(
        source_root=FIXTURES,
        vulnerability_manifest=VULN_MANIFEST,
        db_path=db_path,
    )
