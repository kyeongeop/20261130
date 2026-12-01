from __future__ import annotations

from datetime import UTC, datetime, timedelta

import pytest

from app.policy.engine import (
    DEFAULT_FALLBACK_DAYS,
    CaseFact,
    RuleFact,
    compute_due_at,
    condition_matches,
    select_rule,
)
from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability


def _rule(
    rule_id: int,
    priority: int,
    days: int,
    *,
    reachability=None,
    exposure=None,
    min_data_level=None,
    exception_required=ExceptionRequirement.ANY,
) -> RuleFact:
    return RuleFact(
        id=rule_id,
        name=f"rule-{rule_id}",
        version=1,
        priority=priority,
        deadline_days=days,
        reachability=reachability,
        exposure=exposure,
        min_data_level=min_data_level,
        exception_required=exception_required,
    )


INTERNET_HIGH = CaseFact(
    reachability=Reachability.INTERNET,
    exposure=Exposure.PUBLIC_SERVICE,
    data_level=DataLevel.CONFIDENTIAL,
    has_active_exception=False,
)


def test_priority_first_match_wins():
    strict = _rule(1, 10, 3, reachability=Reachability.INTERNET)
    loose = _rule(2, 20, 14, reachability=Reachability.INTERNET)
    result = select_rule([loose, strict], INTERNET_HIGH)
    assert result.rule is strict
    assert result.fallback_used is False
    assert result.base_deadline_days == 3


def test_min_data_level_is_a_lower_bound():
    rule = _rule(1, 10, 5, min_data_level=DataLevel.CONFIDENTIAL)
    low = CaseFact(
        Reachability.INTERNAL,
        Exposure.RESTRICTED,
        DataLevel.INTERNAL,
        False,
    )
    high = CaseFact(
        Reachability.INTERNAL,
        Exposure.RESTRICTED,
        DataLevel.RESTRICTED,
        False,
    )
    assert condition_matches(rule, low) is False
    assert condition_matches(rule, high) is True


def test_exception_required_and_forbidden():
    required = _rule(1, 10, 45, exception_required=ExceptionRequirement.REQUIRED)
    forbidden = _rule(2, 20, 7, exception_required=ExceptionRequirement.FORBIDDEN)
    with_exception = CaseFact(Reachability.ISOLATED, Exposure.RESTRICTED, DataLevel.PUBLIC, True)
    without_exception = CaseFact(
        Reachability.ISOLATED, Exposure.RESTRICTED, DataLevel.PUBLIC, False
    )
    assert condition_matches(required, with_exception) is True
    assert condition_matches(required, without_exception) is False
    assert condition_matches(forbidden, with_exception) is False
    assert condition_matches(forbidden, without_exception) is True


def test_fallback_when_no_rule_matches():
    rule = _rule(1, 10, 3, reachability=Reachability.INTERNET)
    isolated = CaseFact(Reachability.ISOLATED, Exposure.RESTRICTED, DataLevel.PUBLIC, False)
    result = select_rule([rule], isolated)
    assert result.matched is False
    assert result.fallback_used is True
    assert result.base_deadline_days == DEFAULT_FALLBACK_DAYS == 7


def test_compute_due_at_adds_base_and_extension():
    discovered = datetime(2026, 12, 1, tzinfo=UTC)
    due = compute_due_at(discovered, base_deadline_days=7, extension_days=5)
    assert due == datetime(2026, 12, 13, tzinfo=UTC)


def test_compute_due_at_handles_naive_datetime_as_utc():
    discovered = datetime(2026, 12, 1)
    due = compute_due_at(discovered, base_deadline_days=0, extension_days=0)
    assert due.tzinfo == UTC
    assert due == datetime(2026, 12, 1, tzinfo=UTC)


def test_future_discovered_at_is_clamped_to_now():
    future = datetime(2030, 1, 1, tzinfo=UTC)
    now = datetime(2026, 12, 1, tzinfo=UTC)
    due = compute_due_at(future, 3, 0, now=now)
    assert due == now + timedelta(days=3)


@pytest.mark.parametrize(
    ("days", "expected"),
    [(0, datetime(2026, 12, 1, tzinfo=UTC)), (30, datetime(2026, 12, 31, tzinfo=UTC))],
)
def test_zero_and_long_deadlines(days, expected):
    discovered = datetime(2026, 12, 1, tzinfo=UTC)
    assert compute_due_at(discovered, days, 0) == expected
