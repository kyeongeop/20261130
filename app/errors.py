from __future__ import annotations

from typing import Any


class DomainError(Exception):
    """A business-rule failure that maps to an HTTP error response."""

    def __init__(
        self,
        status_code: int,
        detail: str,
        *,
        code: str | None = None,
        context: dict[str, Any] | None = None,
    ) -> None:
        super().__init__(detail)
        self.status_code = status_code
        self.detail = detail
        self.code = code
        self.context = context or {}

