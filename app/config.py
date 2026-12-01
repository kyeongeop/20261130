from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


REPO_ROOT = Path(__file__).resolve().parent.parent


@dataclass(frozen=True)
class Settings:
    database_path: Path
    fixture_dir: Path


def load_settings(
    database_path: Path | str | None = None,
    fixture_dir: Path | str | None = None,
) -> Settings:
    db_value = database_path or os.getenv("TRIAGE_DB_PATH")
    fixture_value = fixture_dir or os.getenv("TRIAGE_FIXTURE_DIR")
    return Settings(
        database_path=Path(db_value) if db_value else REPO_ROOT / "data" / "triage.db",
        fixture_dir=Path(fixture_value) if fixture_value else REPO_ROOT / "fixtures",
    )
