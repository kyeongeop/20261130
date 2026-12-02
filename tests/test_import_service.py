import json
import sqlite3
from pathlib import Path

from app.db import connect
from app.importer_service import import_file


def _scalar(db_path: Path, sql: str, params: tuple = ()) -> object:
    conn = sqlite3.connect(db_path)
    try:
        return conn.execute(sql, params).fetchone()[0]
    finally:
        conn.close()


def test_import_each_source_creates_records_and_keeps_raw(
    db_path, fixture_paths
):
    osv_report = import_file(db_path, "osv", fixture_paths["osv"])
    nvd_report = import_file(db_path, "nvd", fixture_paths["nvd"])
    csv_report = import_file(
        db_path, "vendor_csv", fixture_paths["vendor_csv"]
    )

    assert (
        osv_report.created,
        osv_report.updated,
        osv_report.skipped,
    ) == (3, 0, 0)
    assert (
        nvd_report.created,
        nvd_report.updated,
        nvd_report.skipped,
    ) == (3, 0, 0)
    assert csv_report.created == 5
    assert _scalar(
        db_path, "SELECT COUNT(*) FROM advisories"
    ) == 11

    raw = _scalar(
        db_path,
        "SELECT raw_record FROM advisories "
        "WHERE source = ? AND source_uid = ?",
        ("vendor_csv", "VSA-2024-0011"),
    )
    assert "ws 拒绝服务漏洞" in raw


def test_reimport_same_file_is_idempotent(db_path, fixture_paths):
    import_file(db_path, "osv", fixture_paths["osv"])
    cases_before = _scalar(db_path, "SELECT COUNT(*) FROM cases")
    advisories_before = _scalar(
        db_path, "SELECT COUNT(*) FROM advisories"
    )

    second = import_file(db_path, "osv", fixture_paths["osv"])

    assert (
        second.total,
        second.created,
        second.updated,
        second.skipped,
    ) == (3, 0, 0, 3)
    assert _scalar(db_path, "SELECT COUNT(*) FROM cases") == cases_before
    assert (
        _scalar(db_path, "SELECT COUNT(*) FROM advisories")
        == advisories_before
    )
    assert _scalar(db_path, "SELECT COUNT(*) FROM import_runs") == 2


def test_cross_source_cve_merge_single_case(db_path, fixture_paths):
    import_file(db_path, "osv", fixture_paths["osv"])
    import_file(db_path, "nvd", fixture_paths["nvd"])
    import_file(db_path, "vendor_csv", fixture_paths["vendor_csv"])

    conn = connect(db_path)
    try:
        case = conn.execute(
            "SELECT id FROM cases WHERE cve_id = ?",
            ("CVE-2024-37890",),
        ).fetchone()
        assert case is not None
        linked = conn.execute(
            "SELECT source FROM advisories WHERE case_id = ?",
            (case["id"],),
        ).fetchall()
        assert {row["source"] for row in linked} == {
            "osv",
            "nvd",
            "vendor_csv",
        }
        assert len(linked) == 3
    finally:
        conn.close()


def test_non_cve_advisory_uses_source_scoped_identity(
    db_path, fixture_paths
):
    import_file(db_path, "vendor_csv", fixture_paths["vendor_csv"])
    case = connect(db_path).execute(
        "SELECT * FROM cases "
        "WHERE canonical_type = ? AND canonical_value = ?",
        ("VENDOR_CSV", "VSA-2024-0013"),
    ).fetchone()
    assert case is not None
    assert case["cve_id"] is None


def test_changed_content_updates_instead_of_duplicating(
    db_path, fixture_paths, tmp_path
):
    source = tmp_path / "osv_changed.json"
    data = json.loads(
        fixture_paths["osv"].read_text(encoding="utf-8")
    )
    source.write_text(json.dumps(data), encoding="utf-8")
    first = import_file(db_path, "osv", source)
    assert first.created == 3

    data[0]["details"] = "updated description from vendor"
    source.write_text(json.dumps(data), encoding="utf-8")
    second = import_file(db_path, "osv", source)

    assert (second.updated, second.created, second.skipped) == (1, 0, 2)
    assert _scalar(
        db_path, "SELECT COUNT(*) FROM advisories"
    ) == 3
    assert _scalar(
        db_path,
        "SELECT summary FROM advisories "
        "WHERE source_uid = 'CVE-2024-3727'",
    ) == "updated description from vendor"
