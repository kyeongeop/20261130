from __future__ import annotations

import hashlib
import re
from datetime import UTC, datetime
from pathlib import Path

from app.config import Settings
from app.schemas import (
    ArtifactFeature,
    Assessment,
    Conclusion,
    EvidenceResult,
    Signal,
    VersionFeature,
)
from app.versions import compare_versions, satisfies_operator


def utc_now() -> str:
    return datetime.now(UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def _version_evidence(
    feature: VersionFeature,
    installed_version: str,
    distro: str,
    index: int,
) -> EvidenceResult:
    feature_id = feature.id or f"version-{index}"
    label = feature.description or feature_id
    try:
        if feature.kind == "regex":
            matched = re.search(feature.pattern or "", installed_version) is not None
            detail = f"{label}: version regex {'matched' if matched else 'did not match'}"
        else:
            comparison = compare_versions(
                installed_version,
                feature.value or "",
                comparator=feature.comparator,
                distro=distro,
            )
            matched = (
                comparison == 0
                if feature.kind == "exact"
                else satisfies_operator(comparison, feature.operator)
            )
            detail = (
                f"{label}: installed {installed_version} {feature.operator} "
                f"{feature.value} is {matched}"
            )
    except (TypeError, ValueError) as exc:
        return EvidenceResult(
            feature_id=feature_id,
            source="version",
            kind=feature.kind,
            signal=None,
            matched=False,
            decidable=False,
            detail=f"{label}: version check failed: {exc}",
            observed=installed_version,
        )

    return EvidenceResult(
        feature_id=feature_id,
        source="version",
        kind=feature.kind,
        signal=feature.signal if matched else None,
        matched=matched,
        decidable=True,
        detail=detail,
        observed=installed_version,
    )


def _pattern_bytes(feature: ArtifactFeature) -> bytes:
    if feature.encoding == "hex":
        return bytes.fromhex(feature.pattern or "")
    return (feature.pattern or "").encode(feature.encoding)


def _read_artifact(feature: ArtifactFeature, max_scan_bytes: int) -> bytes:
    path = Path(feature.path).expanduser()
    if not path.exists():
        raise FileNotFoundError(f"artifact does not exist: {path}")
    if not path.is_file():
        raise IsADirectoryError(f"artifact is not a regular file: {path}")

    size_limit = min(feature.max_bytes or max_scan_bytes, max_scan_bytes)
    size = path.stat().st_size
    if size > size_limit:
        raise ValueError(f"artifact size {size} exceeds scan limit {size_limit}")
    return path.read_bytes()


def _match_bytes(data: bytes, pattern: bytes, feature: ArtifactFeature) -> bool:
    if feature.kind == "sha256":
        return hashlib.sha256(data).hexdigest() == (feature.pattern or "").lower()
    if feature.match_mode == "contains":
        haystack = data if feature.case_sensitive else data.lower()
        needle = pattern if feature.case_sensitive else pattern.lower()
        return needle in haystack
    if feature.match_mode == "exact":
        if feature.case_sensitive:
            return data == pattern
        return data.lower() == pattern.lower()
    flags = 0 if feature.case_sensitive else re.IGNORECASE
    return re.search(pattern, data, flags) is not None


def _artifact_evidence(
    feature: ArtifactFeature,
    max_scan_bytes: int,
    index: int,
) -> EvidenceResult:
    feature_id = feature.id or f"artifact-{index}"
    label = feature.description or feature_id
    missing_signals = {
        "patched": Signal.PATCHED,
        "unpatched": Signal.VULNERABLE,
    }

    try:
        data = _read_artifact(feature, max_scan_bytes)
        pattern = _pattern_bytes(feature)
        matched = _match_bytes(data, pattern, feature)
    except (
        FileNotFoundError,
        IsADirectoryError,
        PermissionError,
        OSError,
        ValueError,
        re.error,
    ) as exc:
        missing_signal = missing_signals.get(feature.when_missing)
        return EvidenceResult(
            feature_id=feature_id,
            source="artifact",
            kind=feature.kind,
            signal=missing_signal,
            matched=False,
            decidable=missing_signal is not None,
            detail=f"{label}: artifact could not be inspected: {exc}",
            path=feature.path,
        )

    if matched:
        signal = feature.signal
        detail = f"{label}: {feature.kind} feature matched"
    else:
        signal = missing_signals.get(feature.when_missing)
        detail = f"{label}: {feature.kind} feature did not match"

    observed = None
    if feature.kind == "sha256":
        observed = hashlib.sha256(data).hexdigest()
    elif matched:
        observed = "matched"
    else:
        observed = "not_matched"

    return EvidenceResult(
        feature_id=feature_id,
        source="artifact",
        kind=feature.kind,
        signal=signal,
        matched=matched,
        decidable=True,
        detail=detail,
        path=feature.path,
        observed=observed,
    )


def _decide(evidence: list[EvidenceResult]) -> tuple[Conclusion, str]:
    artifact_evidence = [
        item for item in evidence if item.source == "artifact" and item.signal is not None
    ]
    version_evidence = [
        item for item in evidence if item.source == "version" and item.signal is not None
    ]

    for source_name, items in (("artifact", artifact_evidence), ("version", version_evidence)):
        patched = [item for item in items if item.signal == Signal.PATCHED]
        vulnerable = [item for item in items if item.signal == Signal.VULNERABLE]
        if patched and vulnerable:
            return (
                Conclusion.UNKNOWN,
                f"Conflicting {source_name} evidence: both patched and vulnerable signals matched.",
            )
        if patched:
            suffix = ""
            if source_name == "artifact" and version_evidence:
                suffix = " Version evidence was superseded by code/binary evidence."
            return (
                Conclusion.PATCHED,
                f"Decisive {source_name} evidence indicates the patch is present.{suffix}",
            )
        if vulnerable:
            suffix = ""
            if source_name == "artifact" and version_evidence:
                suffix = " Version evidence was superseded by code/binary evidence."
            return (
                Conclusion.UNPATCHED,
                f"Decisive {source_name} evidence indicates the vulnerability is present.{suffix}",
            )

    inconclusive = [item for item in evidence if not item.decidable]
    if inconclusive:
        return (
            Conclusion.UNKNOWN,
            "No decisive evidence was obtained; at least one feature could not be evaluated.",
        )
    return (
        Conclusion.UNKNOWN,
        "No decisive evidence was obtained from the configured version or artifact features.",
    )


def assess(
    *,
    installed_version: str,
    distro: str,
    version_features: list[VersionFeature],
    artifact_features: list[ArtifactFeature],
    settings: Settings,
) -> Assessment:
    evidence: list[EvidenceResult] = []
    for index, feature in enumerate(version_features, start=1):
        evidence.append(_version_evidence(feature, installed_version, distro, index))
    for index, feature in enumerate(artifact_features, start=1):
        evidence.append(_artifact_evidence(feature, settings.max_scan_bytes, index))

    conclusion, rationale = _decide(evidence)
    return Assessment(
        conclusion=conclusion,
        rationale=rationale,
        evidence=evidence,
        installed_version=installed_version,
        checked_at=utc_now(),
    )

