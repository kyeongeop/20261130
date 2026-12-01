from __future__ import annotations

from pathlib import Path

from .graph import build_call_graph
from .loader import load_entry_overrides, load_vulnerabilities
from .models import TriageResult
from .storage import TriageStore
from .triage import run_triage


def analyze(
    source_root: str | Path,
    vulnerability_manifest: str | Path,
    entry_manifest: str | Path | None = None,
    db_path: str | Path = "triage.db",
) -> dict:
    """执行一次完整分诊：读入口与源码调用图，对漏洞函数清单逐条下结论。"""

    source_root = Path(source_root).resolve()
    graph = build_call_graph(source_root)

    for qname in load_entry_overrides(entry_manifest):
        node = graph.nodes.get(qname)
        if node is None:
            raise ValueError(f"entry override points to unknown function: {qname}")
        if not node.is_entry:
            node.is_entry = True
            node.entry_reasons.append("explicit entry manifest")

    vulnerabilities = load_vulnerabilities(vulnerability_manifest)
    results: list[TriageResult] = run_triage(graph, vulnerabilities)

    with TriageStore(db_path) as store:
        run_id = store.save_run(str(source_root), graph, results)

    return {
        "run_id": run_id,
        "source_root": str(source_root),
        "entry_points": [
            qname for qname, node in sorted(graph.nodes.items()) if node.is_entry
        ],
        "node_count": len(graph.nodes),
        "edge_count": len(graph.edges),
        "results": [result.to_dict() for result in results],
    }
