from __future__ import annotations

from app.analyzer.models import Verdict
from app.analyzer.storage import TriageStore


def test_run_and_results_persist(analysis_report: dict, db_path) -> None:
    with TriageStore(db_path) as store:
        assert store.latest_run_id() == analysis_report["run_id"]
        rows = store.list_results()
    assert len(rows) == len(analysis_report["results"])
    persisted = {row["vuln_id"]: row for row in rows}
    assert persisted["CVE-2026-1001"]["verdict"] == Verdict.REACHABLE.value


def test_filter_by_verdict(analysis_report: dict, db_path) -> None:
    with TriageStore(db_path) as store:
        reachable = store.list_results(verdict=Verdict.REACHABLE)
        unreachable = store.list_results(verdict=Verdict.UNREACHABLE)
        unknown = store.list_results(verdict=Verdict.UNKNOWN)
    assert [row["vuln_id"] for row in reachable] == ["CVE-2026-1001"]
    assert [row["vuln_id"] for row in unreachable] == ["CVE-2026-1002"]
    assert {row["vuln_id"] for row in unknown} == {
        "CVE-2026-1003",
        "CVE-2026-1004",
    }


def test_get_result_by_vuln_id_returns_paths(analysis_report: dict, db_path) -> None:
    with TriageStore(db_path) as store:
        row = store.get_result("CVE-2026-1001")
        missing = store.get_result("CVE-9999-0000")
    assert row is not None
    assert row["paths"][0][-1]["callee"] == "vulnpkg.legacy.load"
    assert missing is None


def test_empty_store_returns_nothing(tmp_path) -> None:
    with TriageStore(tmp_path / "empty.db") as store:
        assert store.latest_run_id() is None
        assert store.list_results() == []
