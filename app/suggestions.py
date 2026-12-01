from __future__ import annotations

import math
from dataclasses import dataclass, field
from datetime import datetime, timezone


RECENCY_HALF_LIFE_DAYS = 120.0
ACTION_WEIGHTS = {
    "fix": 1.0,
    "patch": 1.0,
    "release": 0.9,
    "commit": 0.8,
    "maintenance": 0.7,
    "review": 0.6,
}


@dataclass(frozen=True)
class Person:
    id: str
    name: str
    team: str
    active: bool = True


@dataclass(frozen=True)
class MaintenanceRecord:
    person_id: str
    repository: str
    package: str
    action: str
    occurred_at: datetime


@dataclass(frozen=True)
class CaseContext:
    id: str
    package: str
    repository: str
    owning_team: str


@dataclass
class RankedCandidate:
    assignee_id: str
    assignee_name: str
    team: str
    score: float
    reasons: list[str] = field(default_factory=list)


@dataclass
class Suggestion:
    primary: RankedCandidate | None
    alternatives: list[RankedCandidate]


def _as_utc(value: datetime) -> datetime:
    if value.tzinfo is None:
        return value.replace(tzinfo=timezone.utc)
    return value.astimezone(timezone.utc)


def _norm(value: str) -> str:
    return value.strip().casefold()


def _age_days(occurred_at: datetime, now: datetime) -> float:
    seconds = (_as_utc(now) - _as_utc(occurred_at)).total_seconds()
    return max(0.0, seconds / 86400.0)


def _recency(occurred_at: datetime, now: datetime) -> float:
    return math.pow(0.5, _age_days(occurred_at, now) / RECENCY_HALF_LIFE_DAYS)


def _date_label(value: datetime) -> str:
    return _as_utc(value).date().isoformat()


def _record_reason(
    noun: str,
    name: str,
    records: list[MaintenanceRecord],
    now: datetime,
) -> str:
    latest = max(records, key=lambda record: _as_utc(record.occurred_at))
    age = round(_age_days(latest.occurred_at, now))
    if age <= 180:
        return f"最近 {age} 天内维护过{noun} {name}（{len(records)} 条记录）"
    return f"曾维护过{noun} {name}（最近记录 {_date_label(latest.occurred_at)}）"


def suggest_assignee(
    case: CaseContext,
    people: list[Person],
    maintenance: list[MaintenanceRecord],
    *,
    now: datetime | None = None,
    alternative_limit: int = 3,
) -> Suggestion:
    """Rank active people using team, package, repository, and recency signals."""

    current_time = _as_utc(now or datetime.now(timezone.utc))
    case_team = _norm(case.owning_team)
    case_package = _norm(case.package)
    case_repository = _norm(case.repository)
    records_by_person: dict[str, list[MaintenanceRecord]] = {}
    for record in maintenance:
        records_by_person.setdefault(record.person_id, []).append(record)

    ranked: list[RankedCandidate] = []
    for person in people:
        if not person.active:
            continue

        person_records = records_by_person.get(person.id, [])
        package_records = [
            record
            for record in person_records
            if _norm(record.package) == case_package
        ]
        repository_records = [
            record
            for record in person_records
            if _norm(record.repository) == case_repository
        ]
        combined_records = [
            record
            for record in package_records
            if _norm(record.repository) == case_repository
        ]
        same_team = bool(person.team.strip()) and _norm(person.team) == case_team
        if not same_team and not package_records and not repository_records:
            continue

        reasons: list[str] = []
        score = 0.0
        if same_team:
            score += 35.0
            reasons.append(f"属于所属团队 {person.team.strip()}")

        package_score = sum(
            _recency(record.occurred_at, current_time)
            * 18.0
            * ACTION_WEIGHTS.get(record.action, 0.6)
            for record in package_records
        )
        if package_records:
            score += min(45.0, package_score)
            reasons.append(
                _record_reason("包", case.package, package_records, current_time)
            )

        repository_score = sum(
            _recency(record.occurred_at, current_time)
            * 10.0
            * ACTION_WEIGHTS.get(record.action, 0.6)
            for record in repository_records
        )
        if repository_records:
            score += min(30.0, repository_score)
            reasons.append(
                _record_reason(
                    "仓库",
                    case.repository,
                    repository_records,
                    current_time,
                )
            )

        combined_score = sum(
            _recency(record.occurred_at, current_time)
            * 8.0
            * ACTION_WEIGHTS.get(record.action, 0.6)
            for record in combined_records
        )
        if combined_records:
            score += min(15.0, combined_score)
            reasons.append(f"同时有包 {case.package} 和仓库 {case.repository} 的维护记录")

        if not reasons:
            reasons.append("属于所属团队")

        ranked.append(
            RankedCandidate(
                assignee_id=person.id,
                assignee_name=person.name,
                team=person.team,
                score=round(score, 2),
                reasons=reasons,
            )
        )

    ranked.sort(key=lambda candidate: (-candidate.score, candidate.assignee_id.casefold()))
    primary = ranked[0] if ranked else None
    alternatives = ranked[1 : max(1, alternative_limit + 1)]
    return Suggestion(primary=primary, alternatives=alternatives)

