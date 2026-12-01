PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS cases (
    id TEXT PRIMARY KEY,
    case_no TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    assignee TEXT NOT NULL,
    due_date TEXT,
    status TEXT NOT NULL,
    evidence_id TEXT NOT NULL,
    local_revision INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS remote_tickets (
    ticket_id TEXT PRIMARY KEY,
    case_no TEXT UNIQUE,
    title TEXT NOT NULL,
    owner TEXT NOT NULL,
    deadline TEXT,
    status TEXT NOT NULL,
    evidence_number TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ticket_links (
    case_id TEXT PRIMARY KEY REFERENCES cases(id) ON DELETE CASCADE,
    ticket_id TEXT NOT NULL UNIQUE REFERENCES remote_tickets(ticket_id),
    baseline_json TEXT NOT NULL,
    remote_revision INTEGER NOT NULL,
    last_synced_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS conflicts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    ticket_id TEXT NOT NULL REFERENCES remote_tickets(ticket_id),
    local_snapshot_json TEXT NOT NULL,
    remote_snapshot_json TEXT NOT NULL,
    baseline_snapshot_json TEXT NOT NULL,
    conflicting_fields_json TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    resolution_json TEXT,
    created_at TEXT NOT NULL,
    resolved_at TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS one_open_conflict_per_ticket
ON conflicts(ticket_id)
WHERE status = 'open';

CREATE TABLE IF NOT EXISTS sync_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    case_id TEXT,
    ticket_id TEXT,
    direction TEXT NOT NULL,
    action TEXT NOT NULL,
    detail_json TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS remote_ticket_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    changed_fields_json TEXT NOT NULL,
    actor TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS sync_events_case_id ON sync_events(case_id, id);
CREATE INDEX IF NOT EXISTS conflicts_case_id ON conflicts(case_id, id);
