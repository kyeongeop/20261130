from unusedpkg import deprecated


def cleanup_legacy_cache() -> None:
    """没有任何入口或可达函数调用它，属于死代码。"""
    deprecated.run()
