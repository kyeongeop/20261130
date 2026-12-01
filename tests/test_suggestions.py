from __future__ import annotations

from datetime import datetime, timedelta, timezone

from app.suggestions import (
    CaseContext,
    MaintenanceRecord,
    Person,
    suggest_assignee,
)


NOW = datetime(2026, 12, 1, tzinfo=timezone.utc)


def test_recent_maintenance_outranks_old_maintenance():
    case = CaseContext("CVE-1", "requests", "checkout-api", "platform")
    people = [
        Person("recent", "Recent", "platform"),
        Person("old", "Old", "platform"),
    ]
    maintenance = [
        MaintenanceRecord(
            "recent",
            "checkout-api",
            "requests",
            "fix",
            NOW - timedelta(days=2),
        ),
        MaintenanceRecord(
            "old",
            "checkout-api",
            "requests",
            "fix",
            NOW - timedelta(days=420),
        ),
    ]

    suggestion = suggest_assignee(case, people, maintenance, now=NOW)

    assert suggestion.primary is not None
    assert suggestion.primary.assignee_id == "recent"
    assert suggestion.primary.score > suggestion.alternatives[0].score


def test_same_team_member_is_candidate_without_history():
    case = CaseContext("CVE-1", "requests", "checkout-api", "platform")
    people = [
        Person("teammate", "Teammate", "platform"),
        Person("unrelated", "Unrelated", "sales"),
    ]

    suggestion = suggest_assignee(case, people, [], now=NOW)

    assert suggestion.primary is not None
    assert suggestion.primary.assignee_id == "teammate"
    assert suggestion.primary.reasons == ["属于所属团队 platform"]
    assert suggestion.alternatives == []


def test_inactive_people_are_not_suggested():
    case = CaseContext("CVE-1", "requests", "checkout-api", "platform")
    people = [Person("inactive", "Inactive", "platform", active=False)]

    suggestion = suggest_assignee(case, people, [], now=NOW)

    assert suggestion.primary is None
    assert suggestion.alternatives == []

