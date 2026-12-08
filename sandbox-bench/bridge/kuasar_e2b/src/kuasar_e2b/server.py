from __future__ import annotations

import json
import os
import socketserver
from importlib.metadata import version
from pathlib import Path
from typing import Any

from .sdk import DomainConfig
from .service import BridgeService


class UnixHTTPServer(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True


class RequestHandler(socketserver.StreamRequestHandler):
    def handle(self) -> None:
        line = self.rfile.readline(16 * 1024 * 1024)
        if not line:
            return
        try:
            message = json.loads(line)
            if not isinstance(message, dict):
                raise ValueError("request must be an object")
            response = self.server.bridge.handle(message)  # type: ignore[attr-defined]
        except Exception as error:
            response = {
                "jsonrpc": "2.0",
                "id": None,
                "error": {"code": -32700, "message": str(error), "data": {"class": "platform_error"}},
            }
        self.wfile.write(json.dumps(response, separators=(",", ":")).encode() + b"\n")


def load_domains(path: str) -> tuple[dict[str, DomainConfig], str, str]:
    document: dict[str, Any] = json.loads(Path(path).read_text())
    domains: dict[str, DomainConfig] = {}
    for item in document.get("domains", []):
        api_key = item.get("api_key", "")
        if environment := item.get("api_key_env"):
            api_key = os.environ.get(environment, "")
        if not api_key:
            raise ValueError(f"API key missing for domain {item.get('id', 'unknown')}")
        domain = DomainConfig(
            provider_key=item["provider_key"],
            placement_domain_id=item["id"],
            api_url=item["api_url"],
            api_key=api_key,
            domain=item.get("domain", ""),
            headers=item.get("headers", {}),
        )
        domains[domain.placement_domain_id] = domain
    if not domains:
        raise ValueError("at least one domain is required")
    return domains, document.get("release", ""), document.get("sdk_version", "2.25.1")


def serve(socket_path: str, config_path: str) -> None:
    domains, release, sdk_version = load_domains(config_path)
    installed_sdk_version = version("e2b")
    if installed_sdk_version != sdk_version:
        raise ValueError(f"E2B SDK mismatch: configured {sdk_version}, installed {installed_sdk_version}")
    service = BridgeService(domains=domains, release=release, sdk_version=installed_sdk_version)
    path = Path(socket_path)
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    if path.exists():
        if not path.is_socket():
            raise ValueError("bridge socket path exists and is not a socket")
        path.unlink()
    with UnixHTTPServer(socket_path, RequestHandler) as server:
        server.bridge = service  # type: ignore[attr-defined]
        os.chmod(socket_path, 0o600)
        try:
            server.serve_forever()
        finally:
            server.server_close()
