from __future__ import annotations

import json

from app.cli import main
from tests.conftest import FIXTURES, VULN_MANIFEST


def test_cli_emits_json_report(tmp_path, capsys) -> None:
    db_path = tmp_path / "cli.db"
    exit_code = main([str(FIXTURES), str(VULN_MANIFEST), "--db", str(db_path)])
    assert exit_code == 0
    report = json.loads(capsys.readouterr().out)
    verdicts = {result["vuln_id"]: result["verdict"] for result in report["results"]}
    assert verdicts["CVE-2026-1001"] == "reachable"
    assert verdicts["CVE-2026-1002"] == "unreachable"
    assert db_path.exists()
