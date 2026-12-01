from __future__ import annotations

from app.analyzer.graph import build_call_graph
from tests.conftest import ENTRY_MANIFEST, FIXTURES


def test_fastapi_route_decorators_are_entries() -> None:
    graph = build_call_graph(FIXTURES)
    create_order = graph.nodes["sample_shop.main.create_order"]
    run_pipeline = graph.nodes["sample_shop.main.run_pipeline"]
    assert create_order.is_entry
    assert any("fastapi route" in reason for reason in create_order.entry_reasons)
    assert run_pipeline.is_entry


def test_main_guard_functions_are_entries() -> None:
    graph = build_call_graph(FIXTURES)
    maintenance = graph.nodes["sample_shop.scripts.run_maintenance"]
    assert maintenance.is_entry
    assert "__main__ guard" in maintenance.entry_reasons


def test_dead_code_is_not_an_entry() -> None:
    graph = build_call_graph(FIXTURES)
    cleanup = graph.nodes["sample_shop.utils.cleanup_legacy_cache"]
    assert not cleanup.is_entry


def test_explicit_entry_manifest_marks_extra_entry(db_path) -> None:
    from app.analyzer.service import analyze
    from tests.conftest import VULN_MANIFEST

    report = analyze(
        source_root=FIXTURES,
        vulnerability_manifest=VULN_MANIFEST,
        entry_manifest=ENTRY_MANIFEST,
        db_path=db_path,
    )
    assert "sample_shop.main.create_order" in report["entry_points"]


def test_unknown_entry_override_raises(db_path) -> None:
    import pytest

    from app.analyzer.service import analyze
    from tests.conftest import VULN_MANIFEST

    override = db_path.parent / "bad-entries.json"
    override.write_text('["sample_shop.main.does_not_exist"]', encoding="utf-8")
    with pytest.raises(ValueError, match="unknown function"):
        analyze(
            source_root=FIXTURES,
            vulnerability_manifest=VULN_MANIFEST,
            entry_manifest=override,
            db_path=db_path,
        )
