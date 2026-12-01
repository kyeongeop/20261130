from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


@dataclass(frozen=True, slots=True)
class Settings:
    database_path: Path
    max_scan_bytes: int = 32 * 1024 * 1024
    package_version: str = "1.0"

    @classmethod
    def from_env(cls) -> Settings:
        database_path = Path(
            os.environ.get(
                "PATCH_VERIFY_DATABASE",
                Path(__file__).resolve().parent.parent / "data" / "verification.db",
            )
        )
        max_scan_bytes = int(
            os.environ.get("PATCH_VERIFY_MAX_SCAN_BYTES", str(32 * 1024 * 1024))
        )
        return cls(database_path=database_path, max_scan_bytes=max_scan_bytes)

