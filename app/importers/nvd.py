"""Importer for NVD CVE API 2.0 JSON responses."""

from __future__ import annotations

import json
from collections.abc import Iterable, Iterator
from pathlib import Path
from typing import Any

from app.cpe import is_real_package, parse_cpe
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
from app.purl import build_purl, ecosystem_from_cpe
from app.severity import (
    cvss_v3_score,
    cvss_version_of,
    severity_from_label,
    severity_from_score,
)


_REFERENCE_KINDS = {
    "VENDOR_ADVISORY": "ADVISORY",
    "THIRD_PARTY_ADVISORY": "ADVISORY",
    "PATCH": "FIX",
    "RELEASE_NOTES": "ARTICLE",
    "TECHNICAL_DETAIL": "ARTICLE",
}


@register
class NvdImporter(AdvisoryImporter):
    source = "nvd"

    def load(self, path: str | Path) -> list[NormalizedAdvisory]:
        data = json.loads(Path(path).read_text(encoding="utf-8"))
        return [self._normalize(cve) for cve in self._cves(data)]

    @staticmethod
    def _cves(data: Any) -> list[dict[str, Any]]:
        if isinstance(data, list):
            items = data
        elif isinstance(data, dict):
            items = data.get("vulnerabilities")
            if items is None:
                items = [data]
        else:
            raise ValueError("NVD input must be a JSON object or array")
        if not isinstance(items, list):
            raise ValueError("NVD vulnerabilities must be an array")

        cves: list[dict[str, Any]] = []
        for item in items:
            if not isinstance(item, dict):
                continue
            cve = item.get("cve", item)
            if isinstance(cve, dict) and cve.get("id"):
                cves.append(cve)
        return cves

    def _normalize(self, cve: dict[str, Any]) -> NormalizedAdvisory:
        source_uid = str(cve["id"]).upper()
        severity, score, vector, version = self._extract_metrics(cve)
        return NormalizedAdvisory(
            source=self.source,
            source_uid=source_uid,
            cve_id=source_uid,
            title=source_uid,
            summary=self._pick_description(cve),
            severity=severity,
            cvss_score=score,
            cvss_vector=vector,
            cvss_version=version,
            packages=self._extract_packages(cve),
            references=[
                NormalizedReference(
                    url=ref["url"],
                    kind=self._reference_kind(ref.get("tags", [])),
                )
                for ref in cve.get("references", [])
                if isinstance(ref, dict) and ref.get("url")
            ],
            raw=make_raw_record(self.source, source_uid, cve),
        )

    @staticmethod
    def _pick_description(cve: dict[str, Any]) -> str | None:
        descriptions = cve.get("descriptions", [])
        for item in descriptions:
            if item.get("lang") == "en" and item.get("value"):
                return str(item["value"])
        return str(descriptions[0]["value"]) if descriptions else None

    @classmethod
    def _extract_metrics(
        cls, cve: dict[str, Any]
    ) -> tuple[Severity, float | None, str | None, str | None]:
        metrics = cve.get("metrics") or {}
        candidates: list[tuple[float, str | None, str | None]] = []
        labels: list[str] = []
        for key in ("cvssMetricV31", "cvssMetricV30", "cvssMetricV2"):
            for entry in metrics.get(key, []) or []:
                data = entry.get("cvssData") or {}
                label = data.get("baseSeverity") or entry.get("baseSeverity")
                if label:
                    labels.append(str(label))
                vector = data.get("vectorString")
                score = data.get("baseScore", entry.get("baseScore"))
                if score is None and vector and str(vector).startswith("CVSS:3"):
                    score = cvss_v3_score(str(vector))
                try:
                    value = float(score)
                except (TypeError, ValueError):
                    continue
                version = cvss_version_of(str(vector)) if vector else (
                    "2.0" if key == "cvssMetricV2" else None
                )
                candidates.append((value, str(vector) if vector else None, version))

        if candidates:
            score, vector, version = max(candidates, key=lambda item: item[0])
            return severity_from_score(score), score, vector, version
        return severity_from_label(labels[0] if labels else None), None, None, None

    def _extract_packages(
        self, cve: dict[str, Any]
    ) -> list[NormalizedPackage]:
        packages: dict[str, NormalizedPackage] = {}
        for configuration in cve.get("configurations", []):
            for cpe_match in _iter_cpe_matches(
                configuration.get("nodes", [])
            ):
                if cpe_match.get("vulnerable", True):
                    self._consume_cpe(cpe_match, packages)
        return list(packages.values())

    @staticmethod
    def _consume_cpe(
        cpe_match: dict[str, Any],
        packages: dict[str, NormalizedPackage],
    ) -> None:
        try:
            cpe = parse_cpe(str(cpe_match["criteria"]))
        except (KeyError, ValueError):
            return
        if not is_real_package(cpe):
            return

        ecosystem = ecosystem_from_cpe(cpe)
        name = cpe["product"]
        namespace = cpe["vendor"] if ecosystem == "maven" else None
        purl = build_purl(ecosystem, name, namespace)
        rng = _build_range(cpe_match, ecosystem, cpe.get("version"))
        existing = packages.get(purl)
        ranges = [rng] if existing is None else [*existing.ranges, rng]
        packages[purl] = NormalizedPackage(
            purl=purl,
            ecosystem=ecosystem,
            name=name,
            namespace=namespace,
            ranges=ranges,
        )

    @staticmethod
    def _reference_kind(tags: Iterable[str]) -> str:
        tag = next(iter(tags), "")
        normalized = str(tag).upper().replace(" ", "_").replace("-", "_")
        return _REFERENCE_KINDS.get(normalized, "WEB")


def _iter_cpe_matches(nodes: Iterable[dict[str, Any]]) -> Iterator[dict[str, Any]]:
    for node in nodes:
        yield from (item for item in node.get("cpeMatch", []) if isinstance(item, dict))
        children = node.get("children")
        if isinstance(children, list):
            yield from _iter_cpe_matches(children)


def _build_range(
    cpe_match: dict[str, Any],
    ecosystem: str,
    cpe_version: str | None = None,
) -> NormalizedRange:
    events: list[dict[str, str]] = []
    has_upper_bound = bool(
        cpe_match.get("versionEndExcluding")
        or cpe_match.get("versionEndIncluding")
    )
    if cpe_match.get("versionStartIncluding"):
        events.append({"introduced": str(cpe_match["versionStartIncluding"])})
    elif cpe_match.get("versionStartExcluding"):
        events.append({"introduced": str(cpe_match["versionStartExcluding"])})
    elif cpe_version and cpe_version not in {"", "*", "-"}:
        events.append({"introduced": cpe_version})
        if not has_upper_bound:
            events.append({"last_affected": cpe_version})
    else:
        events.append({"introduced": "0"})

    if cpe_match.get("versionEndExcluding"):
        events.append({"fixed": str(cpe_match["versionEndExcluding"])})
    elif cpe_match.get("versionEndIncluding"):
        events.append(
            {"last_affected": str(cpe_match["versionEndIncluding"])}
        )
    return NormalizedRange(
        ecosystem=ecosystem,
        events=events,
        raw_constraint=str(cpe_match.get("criteria")),
    )
