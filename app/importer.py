from __future__ import annotations

import hashlib
import json
from datetime import datetime, timezone

from app.schemas import ImportPayload, ImportResultOut
from app.workbench import refresh_suggestions, utc_now


def _iso(value: datetime) -> str:
    if value.tzinfo is None:
        value = value.replace(tzinfo=timezone.utc)
    return value.astimezone(timezone.utc).isoformat()


def _record_key(
    person_id: str,
    repository: str,
    package: str,
    action: str,
    occurred_at: datetime,
    external_id: str | None,
) -> str:
    if external_id:
        return f"id:{external_id}"
    material = "|".join(
        (person_id, repository, package, action, _iso(occurred_at))
    )
    return "sha256:" + hashlib.sha256(material.encode("utf-8")).hexdigest()


def _count_manual_overrides(
    connection,
    case_ids: list[str],
) -> int:
    if not case_ids:
        return 0
    placeholders = ",".join("?" for _ in case_ids)
    row = connection.execute(
        f"""
        SELECT COUNT(*) AS count
        FROM assignment_overrides
        WHERE case_id IN ({placeholders})
        """,
        case_ids,
    ).fetchone()
    return int(row["count"])


def import_payload(
    connection,
    payload: ImportPayload,
    *,
    now: datetime | None = None,
) -> ImportResultOut:
    timestamp = (now or utc_now()).astimezone(timezone.utc).isoformat()
    people = {person.id: person for person in payload.people}
    repositories = {repo.name: repo for repo in payload.repositories}
    cases = {case.id: case for case in payload.cases}
    maintenance = payload.all_maintenance()

    with connection:
        for person in people.values():
            connection.execute(
                """
                INSERT INTO people (id, name, email, team, active, updated_at)
                VALUES (?, ?, ?, ?, ?, ?)
                ON CONFLICT(id) DO UPDATE SET
                    name = excluded.name,
                    email = excluded.email,
                    team = excluded.team,
                    active = excluded.active,
                    updated_at = excluded.updated_at
                """,
                (
                    person.id,
                    person.name,
                    person.email,
                    person.team,
                    int(person.active),
                    timestamp,
                ),
            )

        repo_teams = {
            row["name"]: row["owning_team"]
            for row in connection.execute(
                "SELECT name, owning_team FROM repositories"
            ).fetchall()
        }
        repository_upserts: dict[str, tuple[str, list[str] | None]] = {}
        for repository in repositories.values():
            owning_team = (
                repository.owning_team
                or repo_teams.get(repository.name)
                or "unknown"
            )
            repo_teams[repository.name] = owning_team
            repository_upserts[repository.name] = (
                owning_team,
                sorted(set(repository.packages)),
            )

        inferred_repo_teams = {
            case.repository: case.owning_team
            for case in cases.values()
            if case.owning_team
        }
        for repository in repositories.values():
            if repository.owning_team is None:
                repository.owning_team = (
                    inferred_repo_teams.get(repository.name)
                    or repo_teams.get(repository.name)
                    or "unknown"
                )
                repo_teams[repository.name] = repository.owning_team

        for case in cases.values():
            repo_teams.setdefault(
                case.repository,
                case.owning_team or "unknown",
            )
            repository_upserts.setdefault(
                case.repository,
                (repo_teams[case.repository], None),
            )

        for name, (owning_team, packages) in sorted(repository_upserts.items()):
            if packages is not None:
                packages_json = json.dumps(packages, ensure_ascii=False)
            else:
                existing = connection.execute(
                    "SELECT packages_json FROM repositories WHERE name = ?",
                    (name,),
                ).fetchone()
                packages_json = (
                    existing["packages_json"] if existing else "[]"
                )
            connection.execute(
                """
                INSERT INTO repositories (
                    name, owning_team, packages_json, updated_at
                ) VALUES (?, ?, ?, ?)
                ON CONFLICT(name) DO UPDATE SET
                    owning_team = excluded.owning_team,
                    packages_json = excluded.packages_json,
                    updated_at = excluded.updated_at
                """,
                (
                    name,
                    owning_team,
                    packages_json,
                    timestamp,
                ),
            )
        touched_repositories = set(repository_upserts)

        known_people = {
            row["id"]
            for row in connection.execute("SELECT id FROM people").fetchall()
        }
        upserted_records = 0
        for record in maintenance:
            if record.person_id not in known_people:
                raise ValueError(
                    f"维护记录引用了不存在的人员: {record.person_id}"
                )
            if not record.repository.strip():
                raise ValueError("维护记录缺少仓库")
            if record.repository not in repo_teams:
                repo_teams[record.repository] = "unknown"
                repository_upserts[record.repository] = ("unknown", None)
                touched_repositories.add(record.repository)
                connection.execute(
                    """
                    INSERT INTO repositories (
                        name, owning_team, packages_json, updated_at
                    ) VALUES (?, 'unknown', '[]', ?)
                    ON CONFLICT(name) DO NOTHING
                    """,
                    (record.repository, timestamp),
                )

            key = _record_key(
                record.person_id,
                record.repository,
                record.package,
                record.action,
                record.occurred_at,
                record.id,
            )
            connection.execute(
                """
                INSERT INTO maintenance_records (
                    record_key, person_id, repository, package,
                    action, occurred_at, created_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?)
                ON CONFLICT(record_key) DO UPDATE SET
                    person_id = excluded.person_id,
                    repository = excluded.repository,
                    package = excluded.package,
                    action = excluded.action,
                    occurred_at = excluded.occurred_at
                """,
                (
                    key,
                    record.person_id,
                    record.repository,
                    record.package,
                    record.action,
                    _iso(record.occurred_at),
                    timestamp,
                ),
            )
            upserted_records += 1

        for case in cases.values():
            owning_team = (
                case.owning_team
                or repo_teams.get(case.repository)
                or "unknown"
            )
            imported_assignee = (
                case.assignee_id if case.assignee_id in known_people else None
            )
            connection.execute(
                """
                INSERT INTO cases (
                    id, title, package, repository, owning_team, status,
                    imported_assignee_id, created_at, updated_at
                ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                ON CONFLICT(id) DO UPDATE SET
                    title = excluded.title,
                    package = excluded.package,
                    repository = excluded.repository,
                    owning_team = excluded.owning_team,
                    status = excluded.status,
                    imported_assignee_id = excluded.imported_assignee_id,
                    updated_at = excluded.updated_at
                """,
                (
                    case.id,
                    case.title,
                    case.package,
                    case.repository,
                    owning_team,
                    case.status,
                    imported_assignee,
                    timestamp,
                    timestamp,
                ),
            )

        case_ids = sorted(cases)
        preserved = _count_manual_overrides(connection, case_ids)
        refresh_suggestions(connection, case_ids, now=now or utc_now())

    return ImportResultOut(
        people_upserted=len(people),
            repositories_upserted=len(touched_repositories),
        maintenance_records_upserted=upserted_records,
        cases_upserted=len(cases),
        manual_overrides_preserved=preserved,
        case_ids=case_ids,
    )

