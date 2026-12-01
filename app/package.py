from __future__ import annotations

import hashlib
import io
import json
import zipfile
from importlib import resources
from pathlib import Path
from typing import Any

from app.evaluator import utc_now
from app.repository import VerificationRecord


def _json_bytes(payload: Any) -> bytes:
    return (
        json.dumps(payload, ensure_ascii=False, indent=2, sort_keys=True) + "\n"
    ).encode("utf-8")


def _readme(record: VerificationRecord) -> str:
    confirmed_by = (
        record.confirmation.confirmed_by if record.confirmation else "not confirmed"
    )
    return f"""# Patch verification package

Vulnerability: `{record.vulnerability_id}`
Package: `{record.package_name}`
Installed version: `{record.installed_version}`
Conclusion: `{record.conclusion.value if not record.confirmation else record.confirmation.conclusion.value}`
Confirmed by: `{confirmed_by}`

## Verify

Run the self-contained checker with Python 3.12 or newer:

```bash
python3 verify.py
```

The result is printed as JSON. The bundled paths are absolute paths captured when
the package was generated. On another host, override them without editing the case:

```bash
python3 verify.py --artifact FEATURE_ID=/new/path --installed-version 1.2.3-1
```

Check package integrity before running:

```bash
python3 verify.py --verify-package
```

Use `--expect patched`, `--expect unpatched`, or `--expect unknown` for automation.
The process exits with code 1 when the expectation does not match and code 2 when
the package cannot be evaluated.

Artifact evidence always takes precedence over version evidence. This allows a
distro backport with an unchanged version string to be classified as patched when
the configured code or binary marker is present.
"""


def build_verification_package(
    *,
    record: VerificationRecord,
    package_id: str,
    package_version: str,
    versions_module_path: Path,
    max_scan_bytes: int = 32 * 1024 * 1024,
) -> tuple[bytes, str, str]:
    if record.assessment is None or record.confirmation is None:
        raise ValueError("a package requires an assessment and manual confirmation")

    created_at = utc_now()
    verify_source = (
        resources.files("app.package_assets")
        .joinpath("verify.py")
        .read_text(encoding="utf-8")
    )
    versions_source = versions_module_path.read_text(encoding="utf-8")

    case = {
        "format": "patch-verification-case/1",
        "package_id": package_id,
        "verification_id": record.id,
        "vulnerability_id": record.vulnerability_id,
        "package_name": record.package_name,
        "distro": record.distro,
        "installed_version": record.installed_version,
        "version_features": [
            item.model_dump(mode="json") for item in record.version_features
        ],
        "artifact_features": [
            item.model_dump(mode="json") for item in record.artifact_features
        ],
        "max_scan_bytes": max_scan_bytes,
        "expected": {
            "conclusion": record.conclusion.value,
            "confirmed_conclusion": record.confirmation.conclusion.value,
            "rationale": record.assessment.rationale,
            "checked_at": record.assessment.checked_at,
        },
    }
    assessment = record.assessment.model_dump(mode="json")
    confirmation = record.confirmation.model_dump(mode="json")

    files: dict[str, bytes] = {
        "README.md": _readme(record).encode("utf-8"),
        "verification_case.json": _json_bytes(case),
        "assessment.json": _json_bytes(assessment),
        "confirmation.json": _json_bytes(confirmation),
        "verifier_versions.py": versions_source.encode("utf-8"),
        "verify.py": verify_source.encode("utf-8"),
    }
    file_hashes = {
        name: hashlib.sha256(content).hexdigest()
        for name, content in sorted(files.items())
    }
    manifest = {
        "format": "patch-verification-package/1",
        "package_version": package_version,
        "package_id": package_id,
        "created_at": created_at,
        "verification_id": record.id,
        "vulnerability_id": record.vulnerability_id,
        "package_name": record.package_name,
        "installed_version": record.installed_version,
        "distro": record.distro,
        "assessment_conclusion": record.conclusion.value,
        "conclusion": record.confirmation.conclusion.value,
        "confirmed_by": record.confirmation.confirmed_by,
        "confirmed_at": record.confirmation.confirmed_at,
        "files": file_hashes,
        "reusable": True,
    }
    files["manifest.json"] = _json_bytes(manifest)
    all_hashes = {
        name: hashlib.sha256(content).hexdigest()
        for name, content in sorted(files.items())
    }
    checksum_lines = "\n".join(
        f"{digest}  {name}" for name, digest in sorted(all_hashes.items())
    )
    files["SHA256SUMS"] = (checksum_lines + "\n").encode("utf-8")

    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for name, content in sorted(files.items()):
            info = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            info.external_attr = 0o644 << 16
            archive.writestr(info, content)
    content = buffer.getvalue()
    return content, hashlib.sha256(content).hexdigest(), created_at

