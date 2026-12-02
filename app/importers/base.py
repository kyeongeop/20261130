"""Importer contract, raw-record fingerprinting, and source registry."""

from __future__ import annotations

import hashlib
import json
from abc import ABC, abstractmethod
from pathlib import Path
from typing import Any

from app.models import NormalizedAdvisory, RawRecord


def make_raw_record(
    source: str, source_uid: str, payload: dict[str, Any]
) -> RawRecord:
    canonical = json.dumps(
        payload,
        ensure_ascii=False,
        sort_keys=True,
        separators=(",", ":"),
    )
    return RawRecord(
        source=source,
        source_uid=source_uid,
        payload=payload,
        content_hash=hashlib.sha256(canonical.encode("utf-8")).hexdigest(),
    )


class AdvisoryImporter(ABC):
    source: str = "unknown"

    @abstractmethod
    def load(self, path: str | Path) -> list[NormalizedAdvisory]:
        """Read a local file and return normalized advisories."""


_REGISTRY: dict[str, type[AdvisoryImporter]] = {}


def register(
    importer_cls: type[AdvisoryImporter],
) -> type[AdvisoryImporter]:
    _REGISTRY[importer_cls.source] = importer_cls
    return importer_cls


def get_importer(source: str) -> AdvisoryImporter:
    try:
        return _REGISTRY[source]()
    except KeyError as exc:
        known = ", ".join(sorted(_REGISTRY)) or "<none>"
        raise ValueError(
            f"unknown source {source!r}; known sources: {known}"
        ) from exc


def known_sources() -> list[str]:
    return sorted(_REGISTRY)
