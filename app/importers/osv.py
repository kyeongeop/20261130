"""Importer for OSV-style JSON advisory batches."""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

from app.importers.base import (
    AdvisoryImporter,
    make_raw_record,
    register,
)
from app.models import (
    NormalizedAdvisory,
    NormalizedPackage,
    NormalizedRange,
    NormalizedReference,
    Severity,
)
from app.purl import build_purl, normalize_ecosystem
from app.severity import (
    cvss_v3_score,
    cvss_version_of,
    severity_from_label,
    severity_from_score,
)


_CVE_RE = re.compile(r"^CVE-\d{4}-\d{4,7}$", re.IGNORECASE)
_CONTAINER_KEYS = ("advisories", "vulns", "vulnerabilities")


@register
class OsvImporter(AdvisoryImporter):
    source = "osv"

    def load(self, path: str | Path) -> list[NormalizedAdvisory]:
        data = json.loads(Path(path).read_text(encoding="utf-8"))
        return [self._normalize(record) for record in self._records(data)]

    @staticmethod
    def _records(data: Any) -> list[dict[str, Any]]:
        if isinstance(data, list):
            return [record for record in data if isinstance(record, dict)]
        if not isinstance(data, dict):
            raise ValueError("OSV input must be a JSON object or array")
        for key in _CONTAINER_KEYS:
            if isinstance(data.get(key), list):
                return [record for record in data[key] if isinstance(record, dict)]
        return [data]

    def _normalize(self, record: dict[str, Any]) -> NormalizedAdvisory:
        source_uid = str(record["id"])
        cve_id = self._extract_cve(record, source_uid)
        severity, score, vector, version = self._extract_severity(record)
        summary = record.get("details") or record.get("summary")
        return NormalizedAdvisory(
            source=self.source,
            source_uid=source_uid,
            cve_id=cve_id,
            title=record.get("summary"),
            summary=summary,
            severity=severity,
            cvss_score=score,
            cvss_vector=vector,
            cvss_version=version,
            packages=self._extract_packages(record),
            references=[
                NormalizedReference(
                    url=ref["url"],
                    kind=str(ref.get("type", "WEB")).upper(),
                )
                for ref in record.get("references", [])
                if isinstance(ref, dict) and ref.get("url")
            ],
            raw=make_raw_record(self.source, source_uid, record),
        )

    @staticmethod
    def _extract_cve(
        record: dict[str, Any], source_uid: str
    ) -> str | None:
        if _CVE_RE.fullmatch(source_uid):
            return source_uid.upper()
        for alias in record.get("aliases", []):
            if _CVE_RE.fullmatch(str(alias)):
                return str(alias).upper()
        return None

    @classmethod
    def _extract_severity(
        cls, record: dict[str, Any]
    ) -> tuple[Severity, float | None, str | None, str | None]:
        entries = record.get("severity", [])
        if not isinstance(entries, list):
            entries = [entries]
        labels: list[str] = []
        for entry in entries:
            if not isinstance(entry, dict):
                labels.append(str(entry))
                continue
            text = str(entry.get("score", "")).strip()
            if text.startswith("CVSS:3"):
                score = cvss_v3_score(text)
                if score is not None:
                    return (
                        severity_from_score(score),
                        score,
                        text,
                        cvss_version_of(text),
                    )
            try:
                score = float(text)
            except ValueError:
                if text:
                    labels.append(text)
                continue
            return severity_from_score(score), score, None, None

        database_specific = record.get("database_specific") or {}
        label = (
            record.get("severity_text")
            or database_specific.get("severity")
            or (labels[0] if labels else None)
        )
        return severity_from_label(label), None, None, None

    @staticmethod
    def _extract_packages(record: dict[str, Any]) -> list[NormalizedPackage]:
        packages: list[NormalizedPackage] = []
        for affected in record.get("affected", []):
            if not isinstance(affected, dict):
                continue
            package = affected.get("package") or {}
            name = package.get("name")
            if not name:
                continue
            ecosystem = normalize_ecosystem(package.get("ecosystem"))
            purl = package.get("purl") or build_purl(ecosystem, str(name))
            ranges = [
                NormalizedRange(
                    ecosystem=ecosystem,
                    events=[dict(event) for event in item.get("events", [])],
                    range_type=str(item.get("type", "ECOSYSTEM")).upper(),
                )
                for item in affected.get("ranges", [])
                if isinstance(item, dict) and item.get("events")
            ]
            if not ranges and affected.get("versions"):
                ranges = [
                    NormalizedRange(
                        ecosystem=ecosystem,
                        events=[{"introduced": str(version)}],
                    )
                    for version in affected["versions"]
                ]
            packages.append(
                NormalizedPackage(
                    purl=str(purl),
                    ecosystem=ecosystem,
                    name=str(name),
                    namespace=package.get("namespace"),
                    ranges=ranges,
                )
            )
        return packages
