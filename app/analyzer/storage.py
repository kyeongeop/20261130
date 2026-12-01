from __future__ import annotations

import json
import sqlite3
from pathlib import Path

from .graph import CallGraph
from .models import TriageResult, Verdict

SCHEMA = """
CREATE TABLE IF NOT EXISTS analysis_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    source_root TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE IF NOT EXISTS call_nodes (
    run_id INTEGER NOT NULL,
    qname TEXT NOT NULL,
    file TEXT NOT NULL,
    lineno INTEGER NOT NULL,
    is_entry INTEGER NOT NULL,
    entry_reasons TEXT NOT NULL,
    PRIMARY KEY (run_id, qname)
);
CREATE TABLE IF NOT EXISTS call_edges (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id INTEGER NOT NULL,
    caller TEXT NOT NULL,
    callee TEXT NOT NULL,
    kind TEXT NOT NULL,
    file TEXT NOT NULL,
    lineno INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS triage_results (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id INTEGER NOT NULL,
    vuln_id TEXT NOT NULL,
    package TEXT NOT NULL,
    package_version TEXT,
    vulnerable_function TEXT NOT NULL,
    summary TEXT NOT NULL,
    verdict TEXT NOT NULL,
    reason TEXT NOT NULL,
    matched_call_sites TEXT NOT NULL,
    paths TEXT NOT NULL
);
"""


class TriageStore:
    def __init__(self, db_path: str | Path = "triage.db"):
        self.db_path = str(db_path)
        self._conn = sqlite3.connect(self.db_path)
        self._conn.row_factory = sqlite3.Row
        self._conn.executescript(SCHEMA)
        self._conn.commit()

    def close(self) -> None:
        self._conn.close()

    def __enter__(self) -> "TriageStore":
        return self

    def __exit__(self, *exc: object) -> None:
        self.close()

    def save_run(
        self, source_root: str, graph: CallGraph, results: list[TriageResult]
    ) -> int:
        cur = self._conn.execute(
            "INSERT INTO analysis_runs (source_root) VALUES (?)", (source_root,)
        )
        run_id = int(cur.lastrowid)
        self._conn.executemany(
            "INSERT INTO call_nodes (run_id, qname, file, lineno, is_entry, entry_reasons)"
            " VALUES (?, ?, ?, ?, ?, ?)",
            [
                (
                    run_id,
                    qname,
                    node.file,
                    node.lineno,
                    int(node.is_entry),
                    json.dumps(node.entry_reasons),
                )
                for qname, node in sorted(graph.nodes.items())
            ],
        )
        self._conn.executemany(
            "INSERT INTO call_edges (run_id, caller, callee, kind, file, lineno)"
            " VALUES (?, ?, ?, ?, ?, ?)",
            [
                (run_id, edge.caller, edge.callee, edge.kind.value, edge.file, edge.lineno)
                for edge in graph.edges
            ],
        )
        self._conn.executemany(
            "INSERT INTO triage_results (run_id, vuln_id, package, package_version,"
            " vulnerable_function, summary, verdict, reason, matched_call_sites, paths)"
            " VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
            [
                (
                    run_id,
                    result.vuln.vuln_id,
                    result.vuln.package,
                    result.vuln.package_version,
                    result.vuln.vulnerable_function,
                    result.vuln.summary,
                    result.verdict.value,
                    result.reason,
                    json.dumps([site for site in result.to_dict()["matched_call_sites"]]),
                    json.dumps(result.to_dict()["paths"]),
                )
                for result in results
            ],
        )
        self._conn.commit()
        return run_id

    def latest_run_id(self) -> int | None:
        row = self._conn.execute(
            "SELECT MAX(id) AS run_id FROM analysis_runs"
        ).fetchone()
        return row["run_id"] if row and row["run_id"] is not None else None

    def list_results(
        self, run_id: int | None = None, verdict: Verdict | None = None
    ) -> list[dict]:
        run_id = self.latest_run_id() if run_id is None else run_id
        if run_id is None:
            return []
        sql = "SELECT * FROM triage_results WHERE run_id = ?"
        params: list[object] = [run_id]
        if verdict is not None:
            sql += " AND verdict = ?"
            params.append(verdict.value)
        sql += " ORDER BY id"
        return [self._row_to_dict(row) for row in self._conn.execute(sql, params)]

    def get_result(self, vuln_id: str, run_id: int | None = None) -> dict | None:
        run_id = self.latest_run_id() if run_id is None else run_id
        if run_id is None:
            return None
        row = self._conn.execute(
            "SELECT * FROM triage_results WHERE run_id = ? AND vuln_id = ?",
            (run_id, vuln_id),
        ).fetchone()
        return self._row_to_dict(row) if row else None

    @staticmethod
    def _row_to_dict(row: sqlite3.Row) -> dict:
        return {
            "vuln_id": row["vuln_id"],
            "package": row["package"],
            "package_version": row["package_version"],
            "vulnerable_function": row["vulnerable_function"],
            "summary": row["summary"],
            "verdict": row["verdict"],
            "reason": row["reason"],
            "matched_call_sites": json.loads(row["matched_call_sites"]),
            "paths": json.loads(row["paths"]),
        }
