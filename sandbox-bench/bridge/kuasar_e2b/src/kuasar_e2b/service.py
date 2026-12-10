from __future__ import annotations

import json
import shlex
import sys
import threading
import time
from collections import defaultdict
from typing import Any

from .protocol import PROTOCOL_VERSION, BridgeError, failure, parse_deadline, sanitize, success
from .sdk import DomainConfig, E2BClient, SDKClient


class BridgeService:
    def __init__(
        self,
        domains: dict[str, DomainConfig],
        sdk: SDKClient | None = None,
        release: str = "",
        sdk_version: str = "2.25.1",
    ) -> None:
        self.domains = domains
        self.sdk = sdk or E2BClient()
        self.release = release
        self.sdk_version = sdk_version
        self._clients: dict[tuple[str, str], SDKClient] = {}
        self._sandboxes: dict[tuple[str, str], object] = {}
        self._idempotency: dict[tuple[str, str], str] = {}
        self._locks: dict[tuple[str, str], threading.Lock] = defaultdict(threading.Lock)
        self._pool_lock = threading.RLock()

    def handle(self, message: dict[str, Any]) -> dict[str, Any]:
        request_id = message.get("id")
        try:
            if message.get("jsonrpc") != "2.0":
                raise BridgeError("platform_error", "JSON-RPC 2.0 required")
            method = message.get("method")
            params = message.get("params")
            if not isinstance(method, str) or not isinstance(params, dict):
                raise BridgeError("platform_error", "method and params required")
            if params.get("protocol_version") != PROTOCOL_VERSION:
                raise BridgeError("protocol_mismatch", "bridge protocol version mismatch")
            domain_id = params.get("placement_domain_id")
            if not isinstance(domain_id, str) or not domain_id:
                raise BridgeError("placement_route_missing", "explicit placement_domain_id required")
            domain = self.domains.get(domain_id)
            if domain is None:
                raise BridgeError("placement_route_missing", "placement domain is not configured")
            timeout = parse_deadline(params.get("deadline"))
            result = self._dispatch(method, params, domain, timeout)
            return success(request_id, result)
        except BridgeError as error:
            return failure(request_id, error)
        except TimeoutError as error:
            return failure(request_id, BridgeError("timeout", sanitize(error)))
        except Exception as error:
            print(f"[bridge] dispatch {method} failed: {type(error).__name__}: {error}", file=sys.stderr, flush=True)
            return failure(request_id, BridgeError("platform_error", sanitize(error)))

    def _dispatch(self, method: str, params: dict[str, Any], domain: DomainConfig, timeout: float) -> dict[str, Any]:
        if method == "health":
            return {"protocol_version": PROTOCOL_VERSION, "healthy": True, "actual_numa_mode": ""}
        if method == "version":
            return {
                "protocol_version": PROTOCOL_VERSION,
                "version": "kuasar-e2b-bridge-v1",
                "release": self.release,
                "sdk_version": self.sdk_version,
                "components": {"bridge": "v1", "e2b": self.sdk_version},
            }
        if method == "create":
            return self._create(params, domain, timeout)
        sandbox_id = params.get("sandbox_id")
        if not isinstance(sandbox_id, str) or not sandbox_id:
            raise BridgeError("platform_error", "sandbox_id required")
        key = (domain.placement_domain_id, sandbox_id)
        with self._locks[key]:
            if method == "connect_resume":
                sandbox = self._client(domain).connect(domain, sandbox_id, timeout)
                self._sandboxes[key] = sandbox
                return {"sandbox_id": sandbox_id, "state": "running"}
            sandbox = self._sandboxes.get(key)
            if sandbox is None:
                sandbox = self._client(domain).connect(domain, sandbox_id, timeout)
                self._sandboxes[key] = sandbox
            if method == "exec":
                # Reconnect per exec: the cached Sandbox's envd access token
                # goes stale after ~8 minutes, which kills long cells (v2
                # tasks run ~65 s each, 10 per cell ≈ 11 min). A fresh
                # connect() is a cheap control-plane handshake that issues a
                # new token and refreshes the sandbox TTL; the sandbox itself
                # keeps running untouched.
                # Retry the connect up to 3 times: the platform occasionally
                # fails a connect with a transient error (observed as
                # instant platform_error mid-cell while the sandbox stays
                # healthy — a bare SDK probe of the same pattern is 10/10
                # green). A failed connect never dispatched an exec, so
                # retrying it cannot double-run the workload.
                fresh = None
                last_error: Exception | None = None
                for attempt in range(3):
                    try:
                        fresh = self._client(domain).connect(domain, sandbox_id, timeout)
                        break
                    except Exception as error:  # noqa: BLE001 - sanitize below
                        last_error = error
                        print(f"[bridge] connect attempt {attempt} for {sandbox_id} failed: {type(error).__name__}: {error}", file=sys.stderr, flush=True)
                        time.sleep(1.5 * (attempt + 1))
                if fresh is None:
                    raise BridgeError("platform_error", sanitize(last_error)) from last_error
                self._sandboxes[key] = fresh
                return self._exec(fresh, sandbox_id, params, timeout)
            if method == "info":
                return self._info(sandbox, sandbox_id)
            if method == "pause":
                sandbox.pause()
                return {"sandbox_id": sandbox_id, "state": "paused"}
            if method == "kill":
                try:
                    sandbox.kill()
                except Exception as error:
                    raise BridgeError("cleanup_failed", sanitize(error)) from error
                self._sandboxes.pop(key, None)
                # Purge idempotency entries for the dead sandbox: a later
                # create reusing the key must provision a fresh sandbox,
                # not resurrect this deleted ID.
                with self._pool_lock:
                    stale = [token for token, cached in self._idempotency.items() if cached == sandbox_id]
                    for token in stale:
                        self._idempotency.pop(token, None)
                return {"sandbox_id": sandbox_id, "deleted": True}
            raise BridgeError("platform_error", f"unknown operation {method}")

    def _client(self, domain: DomainConfig) -> SDKClient:
        key = (domain.provider_key, domain.placement_domain_id)
        with self._pool_lock:
            client = self._clients.get(key)
            if client is None:
                factory = getattr(self.sdk, "client", None)
                client = factory(domain) if factory is not None else self.sdk
                self._clients[key] = client
            return client

    def _create(self, params: dict[str, Any], domain: DomainConfig, timeout: float) -> dict[str, Any]:
        idempotency_key = params.get("idempotency_key")
        template_id = params.get("template_id")
        if not isinstance(idempotency_key, str) or not idempotency_key:
            raise BridgeError("platform_error", "idempotency_key required")
        if not isinstance(template_id, str) or not template_id:
            raise BridgeError("template_binding_missing", "template_id required")
        idempotency = (domain.placement_domain_id, idempotency_key)
        with self._pool_lock:
            existing = self._idempotency.get(idempotency)
        if existing is not None:
            # A cached ID may point at a sandbox that died without a bridge
            # kill (platform restart, failed cleanup). Resurrecting it would
            # fail every later probe/exec/delete with opaque platform errors,
            # so verify liveness and provision fresh when it is gone.
            try:
                sandbox = self._client(domain).connect(domain, existing, timeout)
            except Exception:
                with self._pool_lock:
                    if self._idempotency.get(idempotency) == existing:
                        self._idempotency.pop(idempotency, None)
                    self._sandboxes.pop((domain.placement_domain_id, existing), None)
            else:
                with self._pool_lock:
                    self._sandboxes[(domain.placement_domain_id, existing)] = sandbox
                return {"sandbox_id": existing, "template_id": template_id, "state": "created"}
        with self._pool_lock:
            sandbox = self._create_with_retry(domain, template_id, timeout)
            sandbox_id = getattr(sandbox, "sandbox_id", "")
            if not sandbox_id:
                raise BridgeError("platform_error", "SDK returned an empty sandbox ID")
            self._idempotency[idempotency] = sandbox_id
            self._sandboxes[(domain.placement_domain_id, sandbox_id)] = sandbox
            return {"sandbox_id": sandbox_id, "template_id": template_id, "state": "created"}

    def _create_with_retry(self, domain: DomainConfig, template_id: str, timeout: float) -> object:
        # Kuasar admission rejects creates with 503 "node resources temporarily
        # unavailable" when a just-deleted sandbox's budget has not settled yet.
        # Admission rejects before launch, so retrying cannot orphan a sandbox.
        client = self._client(domain)
        delay = 0.25
        last_error: Exception | None = None
        for _ in range(8):
            try:
                return client.create(domain, template_id, timeout)
            except Exception as error:  # noqa: BLE001 - classified below
                message = str(error)
                if "503" not in message and "temporarily unavailable" not in message:
                    raise
                last_error = error
                time.sleep(delay)
                delay = min(delay * 2, 2.0)
        raise BridgeError("platform_error", f"create retry exhausted: {last_error}")

    def _exec(self, sandbox: object, sandbox_id: str, params: dict[str, Any], timeout: float) -> dict[str, Any]:
        command = params.get("command")
        if not isinstance(command, list) or not command or not all(isinstance(part, str) for part in command):
            raise BridgeError("platform_error", "exec command must be a string array")
        started = time.monotonic()
        result = sandbox.commands.run(shlex.join(command), timeout=timeout)
        # Between workload tasks, drop the guest page cache: each WL-MIX task
        # leaves ~300-500 MiB of deleted-file cache behind, and after ~470-560 s
        # of accumulation the guest stops answering envd (observed 5x as
        # platform_error at the same sandbox age; bare sleep probes never hit
        # it). Best-effort only — a cleanup hiccup must not fail the task.
        if "workloads" in command and "run" in command:
            try:
                sandbox.commands.run("sync; echo 3 > /proc/sys/vm/drop_caches", timeout=30)
            except Exception:
                pass
        stdout = result.stdout
        try:
            payload: Any = json.loads(stdout)
        except (json.JSONDecodeError, TypeError):
            payload = None
        return {
            "sandbox_id": sandbox_id,
            "exit_code": result.exit_code,
            "stdout": stdout,
            "stderr": result.stderr,
            "duration_ms": (time.monotonic() - started) * 1000,
            "payload": payload,
        }

    def _info(self, sandbox: object, sandbox_id: str) -> dict[str, Any]:
        getter = getattr(sandbox, "get_info", None)
        if getter is None:
            raise BridgeError("capability_unsupported", "SDK info is unavailable")
        info = getter()
        get = info.get if isinstance(info, dict) else lambda key, default="": getattr(info, key, default)
        vcpu_count = get("cpuCount", get("cpu_count", 0))
        memory_mib = get("memoryMB", get("memory_mb", 0))
        measured_vcpu, measured_mem_mib = self._measure_resources(sandbox)
        if measured_vcpu:
            vcpu_count = measured_vcpu
        if measured_mem_mib:
            memory_mib = measured_mem_mib
        return {
            "sandbox_id": get("sandboxID", get("sandbox_id", sandbox_id)),
            "template_id": get("templateID", get("template_id", "")),
            "state": get("state", "unknown"),
            "actual_numa_mode": "",
            "observer_trusted": False,
            "vcpu_count": vcpu_count,
            "memory_mib": memory_mib,
        }

    @staticmethod
    def _measure_resources(sandbox: object) -> tuple[int, int]:
        # The control-plane API reports the admission budget, not the guest VM's
        # actual size; measure inside the guest for ground truth.
        try:
            result = sandbox.commands.run(
                "nproc; awk '/^MemTotal:/{print int($2/1024)}' /proc/meminfo", timeout=30
            )
            if result.exit_code != 0:
                return 0, 0
            lines = [line.strip() for line in result.stdout.splitlines() if line.strip()]
            vcpu = int(lines[0]) if len(lines) > 0 else 0
            mem_mib = int(lines[1]) if len(lines) > 1 else 0
            return vcpu, mem_mib
        except Exception:  # noqa: BLE001 - fall back to API-reported values
            return 0, 0
