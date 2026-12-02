"""Idempotent import pipeline from normalized advisories to SQLite."""

from __future__ import annotations

import sqlite3
from dataclasses import dataclass
from pathlib import Path

from app.db import dumps, session
from app.importers import get_importer
from app.models import NormalizedAdvisory, Severity
from app.severity import pick_highest


@dataclass(frozen=True, slots=True)
class ImportReport:
    source: str
    file_path: str
    total: int
    created: int
    updated: int
    skipped: int
    run_id: int


def import_file(
    db_path: str | Path,
    source: str,
    file_path: str | Path,
) -> ImportReport:
    """Import one local file atomically; unchanged records are skipped."""
    importer = get_importer(source)
    advisories = importer.load(file_path)
    counts = {"created": 0, "updated": 0, "skipped": 0}

    with session(db_path) as conn:
        cursor = conn.execute(
            "INSERT INTO import_runs (source, file_path) VALUES (?, ?)",
            (source, str(file_path)),
        )
        run_id = int(cursor.lastrowid)
        for advisory in advisories:
            _upsert_advisory(conn, advisory, run_id, counts)
        conn.execute(
            """
            UPDATE import_runs
               SET finished_at = datetime('now'), total = ?, created = ?,
                   updated = ?, skipped = ?
             WHERE id = ?
            """,
            (
                len(advisories),
                counts["created"],
                counts["updated"],
                counts["skipped"],
                run_id,
            ),
        )

    return ImportReport(
        source=source,
        file_path=str(file_path),
        total=len(advisories),
        created=counts["created"],
        updated=counts["updated"],
        skipped=counts["skipped"],
        run_id=run_id,
    )


def _upsert_advisory(
    conn: sqlite3.Connection,
    advisory: NormalizedAdvisory,
    run_id: int,
    counts: dict[str, int],
) -> None:
    existing = conn.execute(
        "SELECT id, content_hash, case_id FROM advisories "
        "WHERE source = ? AND source_uid = ?",
        (advisory.source, advisory.source_uid),
    ).fetchone()
    previous_case_id = (
        int(existing["case_id"])
        if existing is not None and existing["case_id"] is not None
        else None
    )

    if existing is not None:
        advisory_id = int(existing["id"])
        if existing["content_hash"] == advisory.raw.content_hash:
            counts["skipped"] += 1
            return
        _replace_advisory(conn, advisory_id, advisory, run_id)
        counts["updated"] += 1
    else:
        advisory_id = _insert_advisory(conn, advisory, run_id)
        counts["created"] += 1

    canonical_type, canonical_value = advisory.canonical_key
    case_id = _upsert_case(conn, canonical_type, canonical_value, advisory)
    conn.execute(
        "UPDATE advisories SET case_id = ? WHERE id = ?",
        (case_id, advisory_id),
    )
    _refresh_case(conn, case_id)
    if previous_case_id is not None and previous_case_id != case_id:
        _refresh_case(conn, previous_case_id)
        _delete_empty_case(conn, previous_case_id)


def _insert_advisory(
    conn: sqlite3.Connection,
    advisory: NormalizedAdvisory,
    run_id: int,
) -> int:
    cursor = conn.execute(
        """
        INSERT INTO advisories (
            case_id, source, source_uid, cve_id, content_hash, title,
            summary, severity, cvss_score, cvss_vector, cvss_version,
            raw_record, import_run_id
        ) VALUES (NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        (
            advisory.source,
            advisory.source_uid,
            advisory.cve_id,
            advisory.raw.content_hash,
            advisory.title,
            advisory.summary,
            str(advisory.severity),
            advisory.cvss_score,
            advisory.cvss_vector,
            advisory.cvss_version,
            dumps(advisory.raw.payload),
            run_id,
        ),
    )
    advisory_id = int(cursor.lastrowid)
    _insert_children(conn, advisory_id, advisory)
    return advisory_id


def _replace_advisory(
    conn: sqlite3.Connection,
    advisory_id: int,
    advisory: NormalizedAdvisory,
    run_id: int,
) -> None:
    conn.execute(
        "DELETE FROM packages WHERE advisory_id = ?",
        (advisory_id,),
    )
    conn.execute(
        "DELETE FROM advisory_references WHERE advisory_id = ?",
        (advisory_id,),
    )
    conn.execute(
        """
        UPDATE advisories
           SET content_hash = ?, cve_id = ?, title = ?, summary = ?,
               severity = ?, cvss_score = ?, cvss_vector = ?,
               cvss_version = ?, raw_record = ?, import_run_id = ?
         WHERE id = ?
        """,
        (
            advisory.raw.content_hash,
            advisory.cve_id,
            advisory.title,
            advisory.summary,
            str(advisory.severity),
            advisory.cvss_score,
            advisory.cvss_vector,
            advisory.cvss_version,
            dumps(advisory.raw.payload),
            run_id,
            advisory_id,
        ),
    )
    _insert_children(conn, advisory_id, advisory)


def _insert_children(
    conn: sqlite3.Connection,
    advisory_id: int,
    advisory: NormalizedAdvisory,
) -> None:
    for package in advisory.packages:
        conn.execute(
            """
            INSERT OR IGNORE INTO packages
                (advisory_id, purl, ecosystem, name, namespace)
            VALUES (?, ?, ?, ?, ?)
            """,
            (
                advisory_id,
                package.purl,
                package.ecosystem,
                package.name,
                package.namespace,
            ),
        )
        package_row = conn.execute(
            "SELECT id FROM packages WHERE advisory_id = ? AND purl = ?",
            (advisory_id, package.purl),
        ).fetchone()
        if package_row is None:
            continue
        package_id = int(package_row["id"])
        for affected_range in package.ranges:
            conn.execute(
                """
                INSERT INTO affected_ranges
                    (package_id, range_type, events_json, raw_constraint)
                VALUES (?, ?, ?, ?)
                """,
                (
                    package_id,
                    affected_range.range_type,
                    dumps(affected_range.events),
                    affected_range.raw_constraint,
                ),
            )

    for reference in advisory.references:
        conn.execute(
            """
            INSERT OR IGNORE INTO advisory_references
                (advisory_id, url, kind)
            VALUES (?, ?, ?)
            """,
            (advisory_id, reference.url, reference.kind),
        )


def _upsert_case(
    conn: sqlite3.Connection,
    canonical_type: str,
    canonical_value: str,
    advisory: NormalizedAdvisory,
) -> int:
    row = conn.execute(
        "SELECT id FROM cases WHERE canonical_type = ? AND canonical_value = ?",
        (canonical_type, canonical_value),
    ).fetchone()
    if row is not None:
        return int(row["id"])
    cursor = conn.execute(
        """
        INSERT INTO cases (
            canonical_type, canonical_value, cve_id, title, summary,
            severity, cvss_score
        ) VALUES (?, ?, ?, ?, ?, ?, ?)
        """,
        (
            canonical_type,
            canonical_value,
            advisory.cve_id,
            advisory.title,
            advisory.summary,
            str(advisory.severity),
            advisory.cvss_score,
        ),
    )
    return int(cursor.lastrowid)


def _refresh_case(conn: sqlite3.Connection, case_id: int) -> None:
    rows = conn.execute(
        "SELECT severity, cvss_score, title, summary, cve_id "
        "FROM advisories WHERE case_id = ?",
        (case_id,),
    ).fetchall()
    if not rows:
        return

    severities = [Severity(row["severity"]) for row in rows]
    scores = [row["cvss_score"] for row in rows if row["cvss_score"] is not None]
    primary = next((row for row in rows if row["cve_id"]), rows[0])
    conn.execute(
        """
        UPDATE cases
           SET severity = ?, cvss_score = ?, title = COALESCE(?, title),
               summary = COALESCE(?, summary), cve_id = COALESCE(?, cve_id),
               updated_at = datetime('now')
         WHERE id = ?
        """,
        (
            str(pick_highest(severities)),
            max(scores) if scores else None,
            primary["title"],
            primary["summary"],
            primary["cve_id"],
            case_id,
        ),
    )


def _delete_empty_case(conn: sqlite3.Connection, case_id: int) -> None:
    conn.execute(
        """
        DELETE FROM cases
         WHERE id = ?
           AND NOT EXISTS (
               SELECT 1 FROM advisories WHERE case_id = cases.id
           )
        """,
        (case_id,),
    )
