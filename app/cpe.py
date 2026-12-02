"""Minimal CPE 2.3 parser needed for package extraction."""

from __future__ import annotations

from urllib.parse import unquote


_FIELD_NAMES = (
    "part",
    "vendor",
    "product",
    "version",
    "update",
    "edition",
    "language",
    "sw_edition",
    "target_sw",
    "target_hw",
    "other",
)


def parse_cpe(cpe_string: str) -> dict[str, str]:
    """Parse a formatted CPE 2.3 string into named fields."""
    components = cpe_string.split(":")
    if len(components) < 6 or components[0] != "cpe" or components[1] != "2.3":
        raise ValueError(f"not a CPE 2.3 string: {cpe_string!r}")

    fields = {
        name: unquote(value)
        for name, value in zip(_FIELD_NAMES, components[2:], strict=False)
    }
    for name in _FIELD_NAMES[len(components) - 2 :]:
        fields[name] = "*"
    fields["cpe_version"] = "2.3"
    return fields


def is_real_package(cpe: dict[str, str]) -> bool:
    """Reject hardware/OS entries and wildcard-only application entries."""
    if cpe.get("part") != "a":
        return False
    product = cpe.get("product", "*")
    return product not in {"", "*"}
