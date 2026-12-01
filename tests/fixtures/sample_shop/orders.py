from vulnpkg import legacy

from . import db


def place_order(item: str) -> dict:
    record = legacy.load(item)
    db.save_record(record)
    return record
