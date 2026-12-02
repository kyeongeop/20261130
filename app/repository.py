"""Read-side queries that aggregate cases from normalized records."""

from __future__ import annotations

import json
import sqlite3
from pathlib import Path

from app.db import connect


def list_cases(
    db_path: str | Path,
    *,
    severity: str | None = None,
    limit: int = 50,
    offset: int = 0,
) -> list[dict]:
    conn = connect(db_path)
    try:
        sql = "SELECT * FROM cases"
        params: list[object] = []
        if severity:
            sql += " WHERE severity = ?"
            params.append(severity.upper())
        sql += " ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?"
        params.extend((limit, offset))
        return [dict(row) for row in conn.execute(sql, params)]
    finally:
        conn.close()


def count_cases(db_path: str | Path, *, severity: str | None = None) -> int:
    conn = connect(db_path)
    try:
        if severity:
            row = conn.execute(
                "SELECT COUNT(*) AS n FROM cases WHERE severity = ?",
                (severity.upper(),),
            ).fetchone()
        else:
            row = conn.execute("SELECT COUNT(*) AS n FROM cases").fetchone()
        return int(row["n"])
    finally:
        conn.close()


def get_case(db_path: str | Path, case_id: int) -> dict | None:
    conn = connect(db_path)
    try:
        row = conn.execute(
            "SELECT * FROM cases WHERE id = ?", (case_id,)
        ).fetchone()
        if row is None:
            return None
        result = dict(row)
        result["advisories"] = _advisories_for_case(conn, case_id)
        result["packages"] = _packages_for_case(conn, case_id)
        result["references"] = _references_for_case(conn, case_id)
        return result
    finally:
        conn.close()


def get_advisory(db_path: str | Path, advisory_id: int) -> dict | None:
    conn = connect(db_path)
    try:
        row = conn.execute(
            "SELECT * FROM advisories WHERE id = ?", (advisory_id,)
        ).fetchone()
        if row is None:
            return None
        result = dict(row)
        result["raw_record"] = json.loads(result["raw_record"])
        result["packages"] = _packages_for_advisory(conn, advisory_id)
        result["references"] = [
            dict(ref)
            for ref in conn.execute(
                "SELECT url, kind FROM advisory_references "
                "WHERE advisory_id = ? ORDER BY id",
                (advisory_id,),
            )
        ]
        return result
    finally:
        conn.close()


def list_import_runs(db_path: str | Path) -> list[dict]:
    conn = connect(db_path)
    try:
        return [
            dict(row)
            for row in conn.execute(
                "SELECT * FROM import_runs ORDER BY id DESC"
            )
        ]
    finally:
        conn.close()


def _advisories_for_case(
    conn: sqlite3.Connection, case_id: int
) -> list[dict]:
    result = []
    for row in conn.execute(
        "SELECT * FROM advisories WHERE case_id = ? ORDER BY source, id",
        (case_id,),
    ):
        advisory = dict(row)
        advisory["raw_record"] = json.loads(advisory["raw_record"])
        result.append(advisory)
    return result


def _packages_for_case(
    conn: sqlite3.Connection, case_id: int
) -> list[dict]:
    packages = [
        dict(row)
        for row in conn.execute(
            """
            SELECT DISTINCT p.purl, p.ecosystem, p.name, p.namespace
              FROM packages p
              JOIN advisories a ON a.id = p.advisory_id
             WHERE a.case_id = ?
             ORDER BY p.purl
            """,
            (case_id,),
        )
    ]
    for package in packages:
        package["ranges"] = _ranges_for_purl(
            conn, case_id, package["purl"]
        )
    return packages


def _ranges_for_purl(
    conn: sqlite3.Connection, case_id: int, purl: str
) -> list[dict]:
    rows = conn.execute(
        """
        SELECT ar.range_type, ar.events_json, ar.raw_constraint
          FROM affected_ranges ar
          JOIN packages p ON p.id = ar.package_id
          JOIN advisories a ON a.id = p.advisory_id
         WHERE a.case_id = ? AND p.purl = ?
         ORDER BY ar.id
        """,
        (case_id, purl),
    )
    return [
        {
            "range_type": row["range_type"],
            "events": json.loads(row["events_json"]),
            "raw_constraint": row["raw_constraint"],
        }
        for row in rows
    ]


def _packages_for_advisory(
    conn: sqlite3.Connection, advisory_id: int
) -> list[dict]:
    packages = [
        dict(row)
        for row in conn.execute(
            "SELECT * FROM packages WHERE advisory_id = ? ORDER BY id",
            (advisory_id,),
        )
    ]
    for package in packages:
        package["ranges"] = [
            {
                "range_type": row["range_type"],
                "events": json.loads(row["events_json"]),
                "raw_constraint": row["raw_constraint"],
            }
            for row in conn.execute(
                "SELECT * FROM affected_ranges "
                "WHERE package_id = ? ORDER BY id",
                (package["id"],),
            )
        ]
        package.pop("id", None)
        package.pop("advisory_id", None)
    return packages


def _references_for_case(
    conn: sqlite3.Connection, case_id: int
) -> list[dict]:
    references: list[dict] = []
    seen_urls: set[str] = set()
    for row in conn.execute(
        """
        SELECT r.url, r.kind
          FROM advisory_references r
          JOIN advisories a ON a.id = r.advisory_id
         WHERE a.case_id = ?
         ORDER BY r.url, r.id
        """,
        (case_id,),
    ):
        if row["url"] not in seen_urls:
            seen_urls.add(row["url"])
            references.append(dict(row))
    return references
