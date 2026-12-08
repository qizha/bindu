from __future__ import annotations

import re
from datetime import UTC, datetime
from typing import Any

PROTOCOL_VERSION = "v1alpha1"
_SECRET = re.compile(r"(?i)(api_key|apikey|token|access_token|authorization)([\"'\s]*[:=][\"'\s]*)([^ ,;\"'}]+)")


def sanitize(message: object) -> str:
    return _SECRET.sub(r"\1\2[REDACTED]", str(message))


class BridgeError(Exception):
    def __init__(self, error_class: str, message: str) -> None:
        super().__init__(sanitize(message))
        self.error_class = error_class
        self.message = sanitize(message)

    def to_dict(self) -> dict[str, str]:
        return {"class": self.error_class, "message": self.message}


def parse_deadline(value: object) -> float:
    if not isinstance(value, str) or not value:
        raise BridgeError("platform_error", "deadline is required")
    try:
        deadline = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError as error:
        raise BridgeError("platform_error", "invalid deadline") from error
    if deadline.tzinfo is None:
        raise BridgeError("platform_error", "deadline must include a timezone")
    remaining = (deadline.astimezone(UTC) - datetime.now(UTC)).total_seconds()
    if remaining <= 0:
        raise BridgeError("timeout", "deadline exceeded")
    return remaining


def success(request_id: object, result: dict[str, Any]) -> dict[str, Any]:
    return {"jsonrpc": "2.0", "id": request_id, "result": result}


def failure(request_id: object, error: BridgeError) -> dict[str, Any]:
    return {
        "jsonrpc": "2.0",
        "id": request_id,
        "error": {"code": -32000, "message": error.message, "data": error.to_dict()},
    }
