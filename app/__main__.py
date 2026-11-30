from __future__ import annotations

import os

import uvicorn


def main() -> None:
    uvicorn.run(
        "app.main:app",
        host=os.getenv("TRIAGE_HOST", "127.0.0.1"),
        port=int(os.getenv("TRIAGE_PORT", "8000")),
        reload=os.getenv("TRIAGE_RELOAD", "").lower() in {"1", "true", "yes"},
    )


if __name__ == "__main__":
    main()
