class TriageError(Exception):
    """Base class for expected domain errors."""


class NotFoundError(TriageError):
    pass


class ConflictError(TriageError):
    pass


class InvalidOperationError(TriageError):
    pass
