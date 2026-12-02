"""Importer for flat vendor advisory CSV feeds."""

from __future__ import annotations

import csv
import re
from pathlib import Path
from app.constraints import parse_constraints
from app.importers.base import (
    AdvisoryImporter,
    make_raw_record,
    register,
)
from app.models import (
    NormalizedAdvisory,
    NormalizedPackage,
    NormalizedReference,
)
from app.purl import build_purl, normalize_ecosystem
from app.severity import (
    cvss_v3_score,
    cvss_version_of,
    severity_from_label,
    severity_from_score,
)


_CVE_RE = re.compile(r"^CVE-\d{4}-\d{4,7}$", re.IGNORECASE)


@register
class VendorCsvImporter(AdvisoryImporter):
    source = "vendor_csv"

    def load(self, path: str | Path) -> list[NormalizedAdvisory]:
        grouped: dict[str, list[dict[str, str]]] = {}
        with Path(path).open("r", encoding="utf-8-sig", newline="") as handle:
            for row in csv.DictReader(handle):
                clean = {
                    str(key).strip(): (value or "").strip()
                    for key, value in row.items()
                    if key is not None
                }
                uid = clean.get("advisory_id", "")
                if uid:
                    grouped.setdefault(uid, []).append(clean)
        return [self._normalize(uid, rows) for uid, rows in grouped.items()]

    def _normalize(
        self, uid: str, rows: list[dict[str, str]]
    ) -> NormalizedAdvisory:
        head = rows[0]
        score = self._to_float(head.get("cvss_score"))
        vector = head.get("cvss_vector") or None
        if score is None and vector and vector.startswith("CVSS:3"):
            score = cvss_v3_score(vector)

        severity = severity_from_label(head.get("severity"))
        if severity.value == "UNKNOWN" and score is not None:
            severity = severity_from_score(score)

        cve_id = (head.get("cve_id") or "").upper() or None
        if cve_id is not None and not _CVE_RE.fullmatch(cve_id):
            cve_id = None

        return NormalizedAdvisory(
            source=self.source,
            source_uid=uid,
            cve_id=cve_id,
            title=head.get("title") or None,
            summary=head.get("summary") or None,
            severity=severity,
            cvss_score=score,
            cvss_vector=vector,
            cvss_version=(
                head.get("cvss_version")
                or (cvss_version_of(vector) if vector else None)
            ),
            packages=self._build_packages(rows),
            references=self._build_references(head),
            raw=make_raw_record(
                self.source,
                uid,
                {"advisory_id": uid, "rows": rows},
            ),
        )

    @staticmethod
    def _build_packages(
        rows: list[dict[str, str]],
    ) -> list[NormalizedPackage]:
        packages: dict[str, NormalizedPackage] = {}
        for row in rows:
            name = row.get("package_name", "")
            if not name:
                continue
            ecosystem = normalize_ecosystem(row.get("ecosystem"))
            purl = build_purl(ecosystem, name)
            rng = parse_constraints(
                row.get("affected_versions"),
                ecosystem,
                fixed_version=row.get("fixed_version"),
            )
            existing = packages.get(purl)
            ranges = [rng] if existing is None else [*existing.ranges, rng]
            namespace = (
                name.split(":", 1)[0]
                if ecosystem == "maven" and ":" in name
                else None
            )
            packages[purl] = NormalizedPackage(
                purl=purl,
                ecosystem=ecosystem,
                name=name,
                namespace=namespace,
                ranges=ranges,
            )
        return list(packages.values())

    @staticmethod
    def _build_references(
        head: dict[str, str],
    ) -> list[NormalizedReference]:
        references: list[NormalizedReference] = []
        if head.get("advisory_url"):
            references.append(
                NormalizedReference(
                    url=head["advisory_url"],
                    kind="ADVISORY",
                )
            )
        for url in head.get("references", "").split(";"):
            if url.strip():
                references.append(
                    NormalizedReference(url=url.strip(), kind="WEB")
                )
        return references

    @staticmethod
    def _to_float(text: str | None) -> float | None:
        try:
            return float(text) if text else None
        except ValueError:
            return None
