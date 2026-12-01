#!/usr/bin/env python3
"""Offline runner for a patch existence verification package.

The package is self-contained and uses only the Python standard library.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

from verifier_versions import compare_versions, satisfies_operator

DEFAULT_MAX_SCAN_BYTES = 32 * 1024 * 1024


def utc_now() -> str:
    return datetime.now(UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def version_evidence(
    feature: dict[str, Any],
    installed_version: str,
    distro: str,
    index: int,
) -> dict[str, Any]:
    feature_id = feature.get("id") or f"version-{index}"
    label = feature.get("description") or feature_id
    try:
        if feature.get("kind") == "regex":
            matched = re.search(feature.get("pattern", ""), installed_version) is not None
            detail = f"{label}: version regex {'matched' if matched else 'did not match'}"
        else:
            comparison = compare_versions(
                installed_version,
                feature.get("value", ""),
                comparator=feature.get("comparator", "auto"),
                distro=distro,
            )
            matched = (
                comparison == 0
                if feature.get("kind") == "exact"
                else satisfies_operator(comparison, feature.get("operator", ">="))
            )
            detail = (
                f"{label}: installed {installed_version} {feature.get('operator', '>=')} "
                f"{feature.get('value', '')} is {matched}"
            )
    except (TypeError, ValueError) as exc:
        return {
            "feature_id": feature_id,
            "source": "version",
            "kind": feature.get("kind", "compare"),
            "signal": None,
            "matched": False,
            "decidable": False,
            "detail": f"{label}: version check failed: {exc}",
            "path": None,
            "observed": installed_version,
        }
    return {
        "feature_id": feature_id,
        "source": "version",
        "kind": feature.get("kind", "compare"),
        "signal": feature.get("signal") if matched else None,
        "matched": matched,
        "decidable": True,
        "detail": detail,
        "path": None,
        "observed": installed_version,
    }


def pattern_bytes(feature: dict[str, Any]) -> bytes:
    pattern = feature.get("pattern") or ""
    if feature.get("encoding") == "hex":
        return bytes.fromhex(pattern)
    return pattern.encode(feature.get("encoding", "utf-8"))


def read_artifact(feature: dict[str, Any], max_scan_bytes: int) -> bytes:
    path = Path(str(feature.get("path", ""))).expanduser()
    if not path.exists():
        raise FileNotFoundError(f"artifact does not exist: {path}")
    if not path.is_file():
        raise IsADirectoryError(f"artifact is not a regular file: {path}")
    limit = min(int(feature.get("max_bytes") or max_scan_bytes), max_scan_bytes)
    size = path.stat().st_size
    if size > limit:
        raise ValueError(f"artifact size {size} exceeds scan limit {limit}")
    return path.read_bytes()


def match_bytes(data: bytes, pattern: bytes, feature: dict[str, Any]) -> bool:
    if feature.get("kind") == "sha256":
        return hashlib.sha256(data).hexdigest() == str(feature.get("pattern", "")).lower()
    case_sensitive = bool(feature.get("case_sensitive", True))
    mode = feature.get("match_mode", "contains")
    if mode == "contains":
        return (
            pattern in data
            if case_sensitive
            else pattern.lower() in data.lower()
        )
    if mode == "exact":
        return data == pattern if case_sensitive else data.lower() == pattern.lower()
    flags = 0 if case_sensitive else re.IGNORECASE
    return re.search(pattern, data, flags) is not None


def artifact_evidence(
    feature: dict[str, Any],
    max_scan_bytes: int,
    index: int,
) -> dict[str, Any]:
    feature_id = feature.get("id") or f"artifact-{index}"
    label = feature.get("description") or feature_id
    missing_signals = {"patched": "patched", "unpatched": "vulnerable"}
    try:
        data = read_artifact(feature, max_scan_bytes)
        pattern = pattern_bytes(feature)
        matched = match_bytes(data, pattern, feature)
    except (
        FileNotFoundError,
        IsADirectoryError,
        PermissionError,
        OSError,
        ValueError,
        re.error,
    ) as exc:
        missing_signal = missing_signals.get(feature.get("when_missing", "unknown"))
        return {
            "feature_id": feature_id,
            "source": "artifact",
            "kind": feature.get("kind", "text"),
            "signal": missing_signal,
            "matched": False,
            "decidable": missing_signal is not None,
            "detail": f"{label}: artifact could not be inspected: {exc}",
            "path": feature.get("path"),
            "observed": None,
        }
    signal = feature.get("signal") if matched else missing_signals.get(
        feature.get("when_missing", "unknown")
    )
    observed = None
    if feature.get("kind") == "sha256":
        observed = hashlib.sha256(data).hexdigest()
    elif matched:
        observed = "matched"
    else:
        observed = "not_matched"
    return {
        "feature_id": feature_id,
        "source": "artifact",
        "kind": feature.get("kind", "text"),
        "signal": signal,
        "matched": matched,
        "decidable": True,
        "detail": f"{label}: {feature.get('kind', 'text')} feature "
        f"{'matched' if matched else 'did not match'}",
        "path": feature.get("path"),
        "observed": observed,
    }


def decide(evidence: list[dict[str, Any]]) -> tuple[str, str]:
    artifact_evidence_items = [
        item for item in evidence if item["source"] == "artifact" and item["signal"]
    ]
    version_evidence_items = [
        item for item in evidence if item["source"] == "version" and item["signal"]
    ]
    for source_name, items in (
        ("artifact", artifact_evidence_items),
        ("version", version_evidence_items),
    ):
        patched = [item for item in items if item["signal"] == "patched"]
        vulnerable = [item for item in items if item["signal"] == "vulnerable"]
        if patched and vulnerable:
            return (
                "unknown",
                f"Conflicting {source_name} evidence: both patched and vulnerable signals matched.",
            )
        if patched:
            suffix = (
                " Version evidence was superseded by code/binary evidence."
                if source_name == "artifact" and version_evidence_items
                else ""
            )
            return (
                "patched",
                f"Decisive {source_name} evidence indicates the patch is present.{suffix}",
            )
        if vulnerable:
            suffix = (
                " Version evidence was superseded by code/binary evidence."
                if source_name == "artifact" and version_evidence_items
                else ""
            )
            return (
                "unpatched",
                f"Decisive {source_name} evidence indicates the vulnerability is present.{suffix}",
            )
    if any(not item["decidable"] for item in evidence):
        return (
            "unknown",
            "No decisive evidence was obtained; at least one feature could not be evaluated.",
        )
    return (
        "unknown",
        "No decisive evidence was obtained from the configured version or artifact features.",
    )


def apply_path_overrides(
    case: dict[str, Any],
    overrides: dict[str, str],
) -> None:
    known_ids = set()
    for feature in case.get("artifact_features", []):
        feature_id = feature.get("id")
        if feature_id:
            known_ids.add(feature_id)
        if feature_id in overrides:
            feature["path"] = overrides[feature_id]
    unknown_ids = sorted(set(overrides) - known_ids)
    if unknown_ids:
        raise ValueError(f"unknown artifact feature id(s): {', '.join(unknown_ids)}")


def assess(case: dict[str, Any], args: argparse.Namespace) -> dict[str, Any]:
    installed_version = args.installed_version or case.get("installed_version", "")
    if not installed_version:
        raise ValueError("installed version is empty")
    apply_path_overrides(case, args.artifacts)
    distro = case.get("distro", "")
    evidence = []
    for index, feature in enumerate(case.get("version_features", []), start=1):
        evidence.append(version_evidence(feature, installed_version, distro, index))
    max_scan_bytes = int(case.get("max_scan_bytes", DEFAULT_MAX_SCAN_BYTES))
    for index, feature in enumerate(case.get("artifact_features", []), start=1):
        evidence.append(artifact_evidence(feature, max_scan_bytes, index))
    conclusion, rationale = decide(evidence)
    expected = case.get("expected", {}).get("conclusion")
    return {
        "format": "patch-verification-result/1",
        "package_id": case.get("package_id"),
        "verification_id": case.get("verification_id"),
        "vulnerability_id": case.get("vulnerability_id"),
        "package_name": case.get("package_name"),
        "installed_version": installed_version,
        "conclusion": conclusion,
        "rationale": rationale,
        "matches_bundled_conclusion": conclusion == expected if expected else None,
        "evidence": evidence,
        "checked_at": utc_now(),
        "runner": "verify.py/1",
    }


def parse_artifact_overrides(values: list[str]) -> dict[str, str]:
    overrides: dict[str, str] = {}
    for value in values:
        feature_id, separator, path = value.partition("=")
        if not separator or not feature_id.strip() or not path.strip():
            raise ValueError(f"invalid --artifact value: {value!r}; expected FEATURE_ID=PATH")
        overrides[feature_id.strip()] = path.strip()
    return overrides


def verify_checksums(package_dir: Path) -> None:
    checksum_file = package_dir / "SHA256SUMS"
    if not checksum_file.exists():
        raise FileNotFoundError("SHA256SUMS is missing")
    for line in checksum_file.read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        expected, _, filename = line.partition("  ")
        if not filename:
            raise ValueError(f"invalid checksum line: {line!r}")
        target = package_dir / filename
        actual = hashlib.sha256(target.read_bytes()).hexdigest()
        if actual != expected:
            raise ValueError(f"checksum mismatch for {filename}")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Re-run a bundled patch existence verification.",
    )
    parser.add_argument(
        "--case",
        type=Path,
        default=Path(__file__).with_name("verification_case.json"),
        help="path to verification_case.json",
    )
    parser.add_argument(
        "--artifact",
        action="append",
        default=[],
        metavar="FEATURE_ID=PATH",
        help="override an artifact path (repeatable)",
    )
    parser.add_argument("--installed-version", help="override the recorded installed version")
    parser.add_argument(
        "--expect",
        choices=("patched", "unpatched", "unknown"),
        help="exit non-zero unless the computed conclusion matches",
    )
    parser.add_argument("--output", type=Path, help="write the JSON result to this path")
    parser.add_argument(
        "--verify-package",
        action="store_true",
        help="verify SHA256SUMS before running",
    )
    parser.add_argument("--compact", action="store_true", help="emit compact JSON")
    return parser


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    try:
        if args.verify_package:
            verify_checksums(Path(__file__).resolve().parent)
        case = json.loads(args.case.read_text(encoding="utf-8"))
        if not isinstance(case, dict):
            raise TypeError("verification case must be a JSON object")
        args.artifacts = parse_artifact_overrides(args.artifact)
        result = assess(case, args)
        output = json.dumps(result, ensure_ascii=False, indent=None if args.compact else 2)
        if args.output:
            args.output.write_text(output + "\n", encoding="utf-8")
        print(output)
        if args.expect and result["conclusion"] != args.expect:
            print(
                f"expected conclusion {args.expect}, got {result['conclusion']}",
                file=sys.stderr,
            )
            return 1
        return 0
    except (OSError, ValueError, KeyError, TypeError, json.JSONDecodeError) as exc:
        print(f"verification failed: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())


