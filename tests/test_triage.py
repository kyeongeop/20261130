from __future__ import annotations

from app.analyzer.models import Verdict


def _result_by_id(report: dict, vuln_id: str) -> dict:
    return next(result for result in report["results"] if result["vuln_id"] == vuln_id)


def test_reachable_verdict_includes_entry_path(analysis_report: dict) -> None:
    result = _result_by_id(analysis_report, "CVE-2026-1001")
    assert result["verdict"] == Verdict.REACHABLE.value
    assert result["paths"], "reachable verdict must carry evidence path"
    callees = [edge["callee"] for edge in result["paths"][0]]
    assert "vulnpkg.legacy.load" in callees
    assert callees[0] != "vulnpkg.legacy.load", "path must start at an entry chain"


def test_unreachable_verdict_for_dead_code(analysis_report: dict) -> None:
    result = _result_by_id(analysis_report, "CVE-2026-1002")
    assert result["verdict"] == Verdict.UNREACHABLE.value
    assert result["matched_call_sites"], "unreachable still shows where it is referenced"
    assert result["paths"] == []


def test_unknown_verdict_for_dynamic_dispatch(analysis_report: dict) -> None:
    result = _result_by_id(analysis_report, "CVE-2026-1003")
    assert result["verdict"] == Verdict.UNKNOWN.value
    assert "dynamically dispatched" in result["reason"]


def test_unknown_verdict_when_function_never_referenced(analysis_report: dict) -> None:
    result = _result_by_id(analysis_report, "CVE-2026-1004")
    assert result["verdict"] == Verdict.UNKNOWN.value
    assert result["matched_call_sites"] == []


def test_package_version_alone_never_implies_reachable(analysis_report: dict) -> None:
    """SBOM 按版本报出的漏洞，若源码无引用，只能是未知而非可达。"""
    result = _result_by_id(analysis_report, "CVE-2026-1004")
    assert result["package_version"] == "2.0.0"
    assert result["verdict"] != Verdict.REACHABLE.value
    assert result["verdict"] == Verdict.UNKNOWN.value


def test_every_result_uses_one_of_three_verdicts(analysis_report: dict) -> None:
    allowed = {verdict.value for verdict in Verdict}
    for result in analysis_report["results"]:
        assert result["verdict"] in allowed
