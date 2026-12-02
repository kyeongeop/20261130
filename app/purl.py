"""Package URL construction and ecosystem normalization."""

from __future__ import annotations

from urllib.parse import quote


ECOSYSTEM_TO_PURL_TYPE: dict[str, str] = {
    "npm": "npm",
    "nodejs": "npm",
    "node.js": "npm",
    "pypi": "pypi",
    "python": "pypi",
    "maven": "maven",
    "java": "maven",
    "go": "golang",
    "golang": "golang",
    "rubygems": "gem",
    "gem": "gem",
    "ruby": "gem",
    "nuget": "nuget",
    "cargo": "cargo",
    "rust": "cargo",
    "composer": "composer",
    "packagist": "composer",
    "deb": "deb",
    "debian": "deb",
    "ubuntu": "deb",
    "rpm": "rpm",
    "rhel": "rpm",
    "fedora": "rpm",
    "alpine": "apk",
    "apk": "apk",
    "docker": "docker",
    "oci": "docker",
    "generic": "generic",
}

_VENDOR_TO_ECOSYSTEM: dict[str, str] = {
    "nodejs": "npm",
    "websockets": "npm",
    "python": "pypi",
    "python_software_foundation": "pypi",
    "apache": "maven",
    "oracle": "maven",
    "golang": "go",
    "google": "go",
}

_TARGET_SW_TO_ECOSYSTEM: dict[str, str] = {
    "node.js": "npm",
    "nodejs": "npm",
    "python": "pypi",
    "java": "maven",
    "golang": "go",
    "go": "go",
    "rust": "cargo",
    "ruby": "gem",
}


def normalize_ecosystem(ecosystem: str | None) -> str:
    """Return a stable ecosystem label used by normalized records."""
    if not ecosystem:
        return "generic"
    key = ecosystem.strip().casefold()
    return ECOSYSTEM_TO_PURL_TYPE.get(key, key.upper())


def purl_type_for(ecosystem: str | None) -> str:
    normalized = normalize_ecosystem(ecosystem)
    return ECOSYSTEM_TO_PURL_TYPE.get(normalized, normalized.lower())


def build_purl(
    ecosystem: str | None,
    name: str,
    namespace: str | None = None,
) -> str:
    """Build a canonical, versionless purl for an affected package."""
    purl_type = purl_type_for(ecosystem)
    clean_name = name.strip()
    if purl_type == "maven" and namespace is None and ":" in clean_name:
        namespace, clean_name = clean_name.split(":", 1)
    elif purl_type == "npm" and namespace is None and clean_name.startswith("@"):
        scope, _, scoped_name = clean_name.partition("/")
        if scoped_name:
            namespace, clean_name = scope, scoped_name
    elif purl_type == "golang" and namespace is None and "/" in clean_name:
        namespace, _, clean_name = clean_name.rpartition("/")

    parts = [f"pkg:{purl_type}"]
    if namespace:
        parts.append(quote(namespace.strip(), safe="/"))
    parts.append(quote(clean_name, safe=""))
    return "/".join(parts)


def ecosystem_from_cpe(cpe: dict[str, str]) -> str:
    """Infer a package ecosystem from CPE vendor or target software."""
    vendor = cpe.get("vendor", "").casefold()
    target = cpe.get("target_sw", "").casefold()
    return (
        _VENDOR_TO_ECOSYSTEM.get(vendor)
        or _TARGET_SW_TO_ECOSYSTEM.get(target)
        or "generic"
    )

