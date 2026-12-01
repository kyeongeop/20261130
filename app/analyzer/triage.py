from __future__ import annotations

from collections import deque

from .graph import CallGraph
from .models import CallEdge, EdgeKind, TriageResult, Verdict, Vulnerability

MAX_PATHS_PER_RESULT = 5


def _reachable_edges(graph: CallGraph) -> tuple[set[str], dict[str, list[CallEdge]]]:
    """从入口沿 internal 边做 BFS，返回可达节点与每个节点的证据路径。"""

    entries = [qname for qname, node in graph.nodes.items() if node.is_entry]
    paths: dict[str, list[CallEdge]] = {}
    queue: deque[tuple[str, list[CallEdge]]] = deque((entry, []) for entry in entries)
    seen: set[str] = set(entries)
    while queue:
        qname, path = queue.popleft()
        paths.setdefault(qname, path)
        for edge in graph.outgoing(qname):
            if edge.kind is not EdgeKind.INTERNAL:
                continue
            if edge.callee not in graph.nodes:
                continue
            if edge.callee in seen:
                continue
            seen.add(edge.callee)
            queue.append((edge.callee, [*path, edge]))
    return seen, paths


def _matching_edges(graph: CallGraph, vuln: Vulnerability) -> list[CallEdge]:
    target = vuln.vulnerable_function
    return [
        edge
        for edge in graph.edges
        if edge.callee == target or edge.callee.endswith(f".{target}")
    ]


def _collect_paths(
    graph: CallGraph,
    reachable: set[str],
    entry_paths: dict[str, list[CallEdge]],
    matched: list[CallEdge],
) -> list[list[CallEdge]]:
    paths: list[list[CallEdge]] = []
    for edge in matched:
        if edge.caller not in reachable:
            continue
        full_path = [*entry_paths.get(edge.caller, []), edge]
        if full_path not in paths:
            paths.append(full_path)
        if len(paths) >= MAX_PATHS_PER_RESULT:
            break
    return paths


def triage_vulnerability(
    graph: CallGraph,
    vuln: Vulnerability,
    reachable: set[str],
    entry_paths: dict[str, list[CallEdge]],
) -> TriageResult:
    """对单条漏洞函数给出三级结论。

    结论只来自“入口 -> 调用图 -> 漏洞函数”的静态证据：
    包版本号不参与任何判定，因此不会仅凭版本宣称可达。
    """

    matched = _matching_edges(graph, vuln)
    if not matched:
        return TriageResult(
            vuln=vuln,
            verdict=Verdict.UNKNOWN,
            reason="vulnerable function is not referenced anywhere in the project source",
        )

    reachable_matched = [edge for edge in matched if edge.caller in reachable]
    paths = _collect_paths(graph, reachable, entry_paths, matched)

    if reachable_matched:
        unresolved = [edge for edge in reachable_matched if edge.kind is EdgeKind.UNRESOLVED]
        if unresolved and not any(edge.kind is not EdgeKind.UNRESOLVED for edge in reachable_matched):
            return TriageResult(
                vuln=vuln,
                verdict=Verdict.UNKNOWN,
                reason="call reaches a dynamically dispatched reference that cannot be resolved statically",
                matched_call_sites=matched,
                paths=paths,
            )
        return TriageResult(
            vuln=vuln,
            verdict=Verdict.REACHABLE,
            reason="a call chain exists from a project entry point to the vulnerable function",
            matched_call_sites=matched,
            paths=paths,
        )

    if any(edge.kind is EdgeKind.UNRESOLVED for edge in matched):
        return TriageResult(
            vuln=vuln,
            verdict=Verdict.UNKNOWN,
            reason="only unresolved call sites reference the function; reachability cannot be decided",
            matched_call_sites=matched,
        )

    return TriageResult(
        vuln=vuln,
        verdict=Verdict.UNREACHABLE,
        reason="the function is called only from code with no path from any entry point",
        matched_call_sites=matched,
    )


def run_triage(graph: CallGraph, vulnerabilities: list[Vulnerability]) -> list[TriageResult]:
    reachable, entry_paths = _reachable_edges(graph)
    return [
        triage_vulnerability(graph, vuln, reachable, entry_paths)
        for vuln in vulnerabilities
    ]
