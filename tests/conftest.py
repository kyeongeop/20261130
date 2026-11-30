from __future__ import annotations

from collections.abc import Iterator
from datetime import UTC, datetime, timedelta

import pytest
from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app


class FakeClock:
    def __init__(self, value: datetime | None = None) -> None:
        self.value = value or datetime(2026, 11, 30, 9, 0, tzinfo=UTC)

    def __call__(self) -> datetime:
        return self.value

    def advance(self, *, days: int = 0, hours: int = 0) -> None:
        self.value += timedelta(days=days, hours=hours)


@pytest.fixture
def clock() -> FakeClock:
    return FakeClock()


@pytest.fixture
def client(tmp_path, clock: FakeClock) -> Iterator[TestClient]:
    settings = Settings(
        database_path=tmp_path / "triage.db",
        review_window_days=7,
        scheduler_enabled=False,
    )
    application = create_app(settings, clock=clock)
    with TestClient(application) as test_client:
        yield test_client

