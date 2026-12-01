"""修复时限规则引擎。

纯函数实现，不依赖数据库，方便单元测试。
规则按 priority 升序逐条匹配，第一条命中的规则生效；
全部未命中时使用可配置的兜底期限（默认 7 天，即改造前的统一期限）。
"""

from __future__ import annotations

from dataclasses import dataclass
from datetime import UTC, datetime, timedelta

from app.policy.enums import (
    DATA_LEVEL_ORDER,
    DataLevel,
    ExceptionRequirement,
    Exposure,
    Reachability,
)

DEFAULT_FALLBACK_DAYS = 7


@dataclass(frozen=True, slots=True)
class RuleFact:
    """规则引擎视角下的规则（数据库行的轻量投影）。"""

    id: int
    name: str
    version: int
    priority: int
    deadline_days: int
    reachability: Reachability | None
    exposure: Exposure | None
    min_data_level: DataLevel | None
    exception_required: ExceptionRequirement


@dataclass(frozen=True, slots=True)
class CaseFact:
    """参与评估的案件事实。"""

    reachability: Reachability
    exposure: Exposure
    data_level: DataLevel
    has_active_exception: bool


@dataclass(frozen=True, slots=True)
class MatchResult:
    rule: RuleFact | None
    fallback_used: bool

    @property
    def matched(self) -> bool:
        return self.rule is not None

    @property
    def base_deadline_days(self) -> int:
        if self.rule is not None:
            return self.rule.deadline_days
        return DEFAULT_FALLBACK_DAYS


def condition_matches(rule: RuleFact, fact: CaseFact) -> bool:
    """判断单条规则的四个维度是否全部满足。"""
    if rule.reachability is not None and rule.reachability != fact.reachability:
        return False
    if rule.exposure is not None and rule.exposure != fact.exposure:
        return False
    if (
        rule.min_data_level is not None
        and DATA_LEVEL_ORDER[fact.data_level] < DATA_LEVEL_ORDER[rule.min_data_level]
    ):
        return False
    match rule.exception_required:
        case ExceptionRequirement.REQUIRED:
            if not fact.has_active_exception:
                return False
        case ExceptionRequirement.FORBIDDEN:
            if fact.has_active_exception:
                return False
        case ExceptionRequirement.ANY:
            pass
    return True


def select_rule(rules: list[RuleFact], fact: CaseFact) -> MatchResult:
    """按优先级返回第一条命中规则；无命中时返回兜底结果。"""
    ordered = sorted(rules, key=lambda item: (item.priority, item.id))
    for rule in ordered:
        if condition_matches(rule, fact):
            return MatchResult(rule=rule, fallback_used=False)
    return MatchResult(rule=None, fallback_used=True)


def compute_due_at(
    discovered_at: datetime,
    base_deadline_days: int,
    extension_days: int,
    *,
    now: datetime | None = None,
) -> datetime:
    """到期时间 = 发现时间 + 规则期限 + 有效例外延长。

    所有时间统一按 UTC 处理；若传入 naive datetime 则假定其为 UTC。
    """
    discovered_at = _as_utc(discovered_at)
    if now is not None:
        now = _as_utc(now)
        discovered_at = min(discovered_at, now)
    return discovered_at + timedelta(days=base_deadline_days + extension_days)


def _as_utc(value: datetime) -> datetime:
    if value.tzinfo is None:
        return value.replace(tzinfo=UTC)
    return value.astimezone(UTC)
