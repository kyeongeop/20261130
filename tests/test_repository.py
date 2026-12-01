from __future__ import annotations

from datetime import UTC, datetime

import pytest

from app.policy.enums import DataLevel, ExceptionRequirement, Exposure, Reachability
from app.policy.models import CaseCreate, ExceptionCreate, RuleCondition, RuleCreate, RuleUpdate
from app.policy.repository import (
    ConflictError,
    add_exception,
    create_case,
    create_rule,
    delete_rule,
    get_case,
    get_policy_version,
    recalculate_all,
    recalculate_case,
)
from app.policy.serializers import case_out


def _case_payload(**overrides) -> CaseCreate:
    values = {
        "title": "外网 RCE",
        "reachability": Reachability.INTERNET,
        "exposure": Exposure.PUBLIC_SERVICE,
        "data_level": DataLevel.PUBLIC,
        "discovered_at": datetime(2026, 12, 1, tzinfo=UTC),
    }
    values.update(overrides)
    return CaseCreate(**values)


def test_seed_rule_hit_and_due_date(conn):
    row = create_case(conn, _case_payload())
    output = case_out(row)
    assert output.matched_rule_name == "互联网可达漏洞"
    assert output.fallback_used is False
    assert output.deadline_days == 7
    assert output.due_at == datetime(2026, 12, 8, tzinfo=UTC)


def test_high_sensitivity_internet_case_gets_strict_rule(conn):
    row = create_case(conn, _case_payload(data_level=DataLevel.CONFIDENTIAL))
    output = case_out(row)
    assert output.matched_rule_name == "互联网暴露且高敏感数据"
    assert output.deadline_days == 3
    assert output.due_at == datetime(2026, 12, 4, tzinfo=UTC)


def test_isolated_case_uses_isolation_rule(conn):
    row = create_case(
        conn,
        _case_payload(
            reachability=Reachability.ISOLATED,
            exposure=Exposure.RESTRICTED,
            data_level=DataLevel.PUBLIC,
        ),
    )
    output = case_out(row)
    assert output.matched_rule_name == "隔离区漏洞"
    assert output.deadline_days == 30


def test_rule_change_does_not_touch_existing_cases_without_recalc(conn):
    case_row = create_case(conn, _case_payload())
    original_due = case_out(case_row).due_at
    version_before = get_policy_version(conn)

    rule_id = case_row["matched_rule_id"]
    update_rule = RuleUpdate(deadline_days=1)
    from app.policy.repository import update_rule as repo_update_rule

    updated = repo_update_rule(conn, rule_id, update_rule)
    assert updated["version"] == 2
    assert get_policy_version(conn) == version_before + 1

    untouched = get_case(conn, case_row["id"])
    assert case_out(untouched).due_at == original_due
    assert case_out(untouched).matched_rule_version == 1


def test_explicit_recalc_picks_up_new_rule_version(conn):
    case_row = create_case(conn, _case_payload())
    rule_id = case_row["matched_rule_id"]
    from app.policy.repository import update_rule as repo_update_rule

    repo_update_rule(conn, rule_id, RuleUpdate(deadline_days=2))
    recalculated, changed = recalculate_case(conn, case_row["id"])
    output = case_out(recalculated)
    assert changed is True
    assert output.deadline_days == 2
    assert output.matched_rule_version == 2
    assert output.due_at == datetime(2026, 12, 3, tzinfo=UTC)


def test_exception_extends_due_date_after_recalc(conn):
    case_row = create_case(conn, _case_payload())
    add_exception(
        conn,
        ExceptionCreate(case_id=case_row["id"], reason="补偿性控制已上线", extension_days=10),
    )
    before = case_out(get_case(conn, case_row["id"]))
    assert before.extension_days == 0

    recalculated, changed = recalculate_case(conn, case_row["id"])
    output = case_out(recalculated)
    assert changed is True
    assert output.extension_days == 10
    assert output.deadline_days == 7
    assert output.due_at == datetime(2026, 12, 18, tzinfo=UTC)
    assert output.applied_exception_ids


def test_expired_exception_is_ignored(conn):
    case_row = create_case(conn, _case_payload())
    add_exception(
        conn,
        ExceptionCreate(
            case_id=case_row["id"],
            reason="临时例外",
            extension_days=10,
            expires_at=datetime(2026, 11, 30, tzinfo=UTC),
        ),
    )
    recalculated, changed = recalculate_case(conn, case_row["id"])
    output = case_out(recalculated)
    assert changed is False
    assert output.extension_days == 0
    assert output.applied_exception_ids == []


def test_batch_recalc_reports_changed_count(conn):
    first = create_case(conn, _case_payload())
    second = create_case(conn, _case_payload(title="内网问题", reachability=Reachability.INTERNAL))
    from app.policy.repository import update_rule as repo_update_rule

    repo_update_rule(conn, first["matched_rule_id"], RuleUpdate(deadline_days=2))
    result = recalculate_all(conn)
    assert result["recalculated"] == 2
    assert result["changed"] == 1
    assert case_out(get_case(conn, second["id"])).deadline_days == 21


def test_fallback_when_all_rules_disabled(conn):
    conn.execute("UPDATE deadline_rules SET enabled = 0")
    conn.commit()
    row = create_case(conn, _case_payload())
    output = case_out(row)
    assert output.fallback_used is True
    assert output.matched_rule_id is None
    assert output.deadline_days == 7


def test_custom_rule_with_exception_requirement(conn):
    create_rule(
        conn,
        RuleCreate(
            name="例外案件宽限",
            priority=5,
            deadline_days=60,
            condition=RuleCondition(exception_required=ExceptionRequirement.REQUIRED),
        ),
    )
    case_row = create_case(conn, _case_payload())
    add_exception(
        conn,
        ExceptionCreate(case_id=case_row["id"], reason="变更窗口", extension_days=0),
    )
    recalculated, _ = recalculate_case(conn, case_row["id"])
    output = case_out(recalculated)
    assert output.matched_rule_name == "例外案件宽限"
    assert output.deadline_days == 60


def test_referenced_rule_cannot_be_deleted(conn):
    case_row = create_case(conn, _case_payload())
    with pytest.raises(ConflictError):
        delete_rule(conn, case_row["matched_rule_id"])


def test_multiple_active_exceptions_stack(conn):
    case_row = create_case(conn, _case_payload())
    add_exception(conn, ExceptionCreate(case_id=case_row["id"], reason="a", extension_days=3))
    add_exception(conn, ExceptionCreate(case_id=case_row["id"], reason="b", extension_days=4))
    recalculated, _ = recalculate_case(conn, case_row["id"])
    output = case_out(recalculated)
    assert output.extension_days == 7
    assert output.due_at == datetime(2026, 12, 15, tzinfo=UTC)
