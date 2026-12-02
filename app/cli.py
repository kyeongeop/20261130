"""Command-line importer for local advisory files."""

from __future__ import annotations

import argparse

from app.importer_service import import_file
from app.importers import known_sources


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Import a local vulnerability advisory file."
    )
    parser.add_argument(
        "--db",
        default="data/vuln_workbench.db",
        help="SQLite database path",
    )
    parser.add_argument(
        "source",
        choices=known_sources(),
        help="data source name",
    )
    parser.add_argument("file_path", help="local advisory file to import")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    report = import_file(args.db, args.source, args.file_path)
    print(
        f"source={report.source} total={report.total} "
        f"created={report.created} updated={report.updated} "
        f"skipped={report.skipped} run_id={report.run_id}"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
