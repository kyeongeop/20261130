"""批量分诊向导:预览、提交、冲突与撤销的端到端测试."""

from __future__ import annotations

from app import service
from app.schemas import (
    BulkChanges,
    CaseFilter,
    CommitRequest,
    PreviewRequest,
)


def _preview(conn, **kwargs):
    return service.build_preview(conn, PreviewRequest(**kwargs))


def _commit(conn, **kwargs):
    return service.commit_bulk_triage(conn, CommitRequest(**kwargs))


def test_preview_shows_count_changes_and_conflicts(conn):
    preview = _preview(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora"},
        only_unassigned=True,
    )
    assert preview.matched_count == 4
    # CASE-0002/0004 已分别分配给 alice/bob,构成冲突
    assert [c.case_id for c in preview.conflicts] == ["CASE-0002", "CASE-0004"]
    changed_ids = {c.case_id for c in preview.changes}
    assert changed_ids == {"CASE-0001", "CASE-0003"}
    assert all(c.field == "assignee" and c.new == "dora" for c in preview.changes)
    assert preview.change_count == len(preview.changes)
    # 每个匹配案件都有版本快照,供提交时做乐观校验
    assert set(preview.case_versions) == {
        "CASE-0001",
        "CASE-0002",
        "CASE-0003",
        "CASE-0004",
    }


def test_preview_marks_noop_cases_as_unchanged(conn):
    preview = _preview(
        conn,
        filter={"product": "payment", "package": "openssl"},
        changes={"assignee": "alice"},
    )
    assert preview.unchanged == ["CASE-0002"]
    assert {c.case_id for c in preview.changes} == {"CASE-0001"}


def test_preview_filters_by_severity(conn):
    preview = _preview(
        conn,
        filter={"severities": ["critical"]},
        changes={"exception_status": "pending"},
    )
    assert preview.matched_count == 2
    assert {c.case_id for c in preview.changes} == {"CASE-0001", "CASE-0005"}


def test_commit_applies_and_records_undoable_batch(conn):
    result = _commit(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora", "exception_status": "pending"},
    )
    assert result.failed == []
    assert set(result.applied) == {"CASE-0001", "CASE-0002", "CASE-0003", "CASE-0004"}

    rows = conn.execute(
        "SELECT id, assignee, exception_status FROM cases WHERE product = 'payment'"
    ).fetchall()
    for row in rows:
        assert row["assignee"] == "dora"
        assert row["exception_status"] == "pending"

    batch = service.get_batch(conn, result.batch_id)
    assert batch is not None
    assert batch["status"] == "completed"
    # CASE-0003 的例外已是 pending 无需变更,故 7 条明细,均含旧值可撤销
    assert len(batch["items"]) == 7
    old_by_case = {
        (i["case_id"], i["field"]): i["old_value"] for i in batch["items"]
    }
    assert old_by_case[("CASE-0002", "assignee")] == "alice"
    assert old_by_case[("CASE-0004", "exception_status")] == "none"


def test_partial_failure_never_leaves_case_half_updated(conn):
    preview = _preview(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora", "exception_status": "approved"},
    )
    # 模拟预览后 CASE-0001 被他人修改:版本过期
    stale = dict(preview.case_versions)
    stale["CASE-0001"] = stale["CASE-0001"] + 1

    result = _commit(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora", "exception_status": "approved"},
        expected_versions=stale,
    )
    assert [f.case_id for f in result.failed] == ["CASE-0001"]
    assert "CASE-0002" in result.applied

    row = conn.execute(
        "SELECT assignee, exception_status FROM cases WHERE id = 'CASE-0001'"
    ).fetchone()
    # 失败的案件保持原状:两个字段都未被写入,不存在新旧负责人并存
    assert row["assignee"] is None
    assert row["exception_status"] is None

    batch = service.get_batch(conn, result.batch_id)
    assert batch is not None
    assert all(item["case_id"] != "CASE-0001" for item in batch["items"])


def test_only_unassigned_conflict_skips_case_atomically(conn):
    result = _commit(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora", "exception_status": "approved"},
        only_unassigned=True,
    )
    assert [f.case_id for f in result.failed] == ["CASE-0002", "CASE-0004"]
    row = conn.execute(
        "SELECT assignee, exception_status FROM cases WHERE id = 'CASE-0002'"
    ).fetchone()
    # 冲突案件整体跳过:负责人仍是 alice,例外也未被改写
    assert row["assignee"] == "alice"
    assert row["exception_status"] is None


def test_undo_restores_previous_values(conn):
    before = {
        row["id"]: (row["assignee"], row["exception_status"])
        for row in conn.execute("SELECT * FROM cases WHERE product = 'payment'")
    }
    result = _commit(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora", "exception_status": "approved"},
    )
    undo = service.undo_batch(conn, result.batch_id)
    assert undo is not None
    assert undo.status == "undone"
    assert set(undo.restored) == set(before)

    after = {
        row["id"]: (row["assignee"], row["exception_status"])
        for row in conn.execute("SELECT * FROM cases WHERE product = 'payment'")
    }
    assert after == before
    batch = service.get_batch(conn, result.batch_id)
    assert batch is not None
    assert batch["status"] == "undone"


def test_undo_skips_cases_modified_after_batch(conn):
    result = _commit(
        conn,
        filter={"product": "payment"},
        changes={"assignee": "dora"},
    )
    # 批次完成后,CASE-0001 又被他人改派
    conn.execute("UPDATE cases SET assignee = 'erin', version = version + 1 "
                 "WHERE id = 'CASE-0001'")
    undo = service.undo_batch(conn, result.batch_id)
    assert undo is not None
    assert undo.status == "partially_undone"
    assert [f.case_id for f in undo.failed] == ["CASE-0001"]
    row = conn.execute("SELECT assignee FROM cases WHERE id = 'CASE-0001'").fetchone()
    assert row["assignee"] == "erin"
