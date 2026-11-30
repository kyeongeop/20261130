from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path


def _env_bool(name: str, default: bool) -> bool:
    value = os.getenv(name)
    if value is None:
        return default
    return value.strip().lower() in {"1", "true", "yes", "on"}


@dataclass(frozen=True, slots=True)
class Settings:
    database_path: Path
    review_window_days: int = 7
    scheduler_enabled: bool = True
    scheduler_interval_seconds: float = 60.0

    def __post_init__(self) -> None:
        if self.review_window_days < 1:
            raise ValueError("review_window_days must be at least 1")
        if self.scheduler_interval_seconds <= 0:
            raise ValueError("scheduler_interval_seconds must be positive")

    @classmethod
    def from_env(cls) -> Settings:
        return cls(
            database_path=Path(os.getenv("TRIAGE_DB_PATH", "data/triage.db")),
            review_window_days=int(os.getenv("FPE_REVIEW_WINDOW_DAYS", "7")),
            scheduler_enabled=_env_bool("FPE_SCHEDULER_ENABLED", True),
            scheduler_interval_seconds=float(
                os.getenv("FPE_SCHEDULER_INTERVAL_SECONDS", "60")
            ),
        )


DEFAULT_SETTINGS = Settings.from_env()

