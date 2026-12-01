from __future__ import annotations

import argparse
import json

from .analyzer.service import analyze


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="vuln-triage",
        description="基于入口与调用图的漏洞函数可达性分诊",
    )
    parser.add_argument("source_root", help="待分析项目源码根目录")
    parser.add_argument("vulnerability_manifest", help="漏洞函数清单 JSON 路径")
    parser.add_argument("--entries", help="可选的显式入口清单 JSON 路径")
    parser.add_argument("--db", default="triage.db", help="SQLite 数据库路径")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    report = analyze(
        source_root=args.source_root,
        vulnerability_manifest=args.vulnerability_manifest,
        entry_manifest=args.entries,
        db_path=args.db,
    )
    print(json.dumps(report, indent=2, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
