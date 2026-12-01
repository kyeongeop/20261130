from __future__ import annotations

from app.analyzer.graph import build_call_graph
from app.analyzer.models import EdgeKind
from tests.conftest import FIXTURES


def test_graph_contains_project_functions() -> None:
    graph = build_call_graph(FIXTURES)
    assert "sample_shop.orders.place_order" in graph.nodes
    assert "sample_shop.main.OrderController.submit" in graph.nodes


def test_relative_import_resolves_to_internal_edge() -> None:
    graph = build_call_graph(FIXTURES)
    edge = next(
        edge
        for edge in graph.edges
        if edge.caller == "sample_shop.main.OrderController.submit"
        and edge.callee == "sample_shop.orders.place_order"
    )
    assert edge.kind is EdgeKind.INTERNAL


def test_local_variable_method_call_resolves_internally() -> None:
    graph = build_call_graph(FIXTURES)
    edge = next(
        edge
        for edge in graph.edges
        if edge.caller == "sample_shop.main.create_order"
        and edge.callee == "sample_shop.main.OrderController.submit"
    )
    assert edge.kind is EdgeKind.INTERNAL


def test_external_package_call_is_terminal_external_edge() -> None:
    graph = build_call_graph(FIXTURES)
    edge = next(
        edge
        for edge in graph.edges
        if edge.callee == "vulnpkg.legacy.load"
    )
    assert edge.kind is EdgeKind.EXTERNAL


def test_dynamic_dispatch_is_unresolved() -> None:
    graph = build_call_graph(FIXTURES)
    edge = next(
        edge
        for edge in graph.edges
        if edge.caller == "sample_shop.main.run_pipeline"
        and edge.callee == "handler"
    )
    assert edge.kind is EdgeKind.UNRESOLVED
