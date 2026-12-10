import json
from datetime import UTC, datetime, timedelta
from pathlib import Path

import pytest

from kuasar_e2b.protocol import PROTOCOL_VERSION, BridgeError, sanitize
from kuasar_e2b.service import BridgeService, DomainConfig


class CommandResult:
    exit_code = 0
    stdout = '{"ready":true,"duration_ms":1.25}'
    stderr = ""


class Commands:
    def __init__(self) -> None:
        self.timeouts: list[float | None] = []

    def run(self, command: str, timeout: float | None = None) -> CommandResult:
        assert "sandbox-bench-agent" in command
        self.timeouts.append(timeout)
        return CommandResult()


class Sandbox:
    def __init__(self, sandbox_id: str) -> None:
        self.sandbox_id = sandbox_id
        self.commands = Commands()
        self.killed = False

    def pause(self) -> None:
        pass

    def kill(self) -> None:
        self.killed = True

    def get_info(self) -> dict[str, str]:
        return {"sandboxID": self.sandbox_id, "state": "running", "templateID": "tpl-1"}


class FakeSDK:
    def __init__(self) -> None:
        self.created = 0
        self.sandboxes: dict[str, Sandbox] = {}

    def create(self, domain: DomainConfig, template_id: str, timeout: float) -> Sandbox:
        self.created += 1
        sandbox = Sandbox(f"sb-{self.created}")
        self.sandboxes[sandbox.sandbox_id] = sandbox
        return sandbox

    def connect(self, domain: DomainConfig, sandbox_id: str, timeout: float) -> Sandbox:
        return self.sandboxes[sandbox_id]


@pytest.fixture
def service() -> BridgeService:
    sdk = FakeSDK()
    return BridgeService(
        domains={"platform_default": DomainConfig("provider", "platform_default", "http://localhost", "key")},
        sdk=sdk,
        release="release-v0.2.2",
        sdk_version="2.25.1",
    )


def request(method: str, **overrides: object) -> dict[str, object]:
    params: dict[str, object] = {
        "protocol_version": PROTOCOL_VERSION,
        "request_id": "req-1",
        "sandbox_id": "",
        "placement_domain_id": "platform_default",
        "deadline": "2099-01-01T00:00:00Z",
        "idempotency_key": "key-1",
    }
    params.update(overrides)
    return {"jsonrpc": "2.0", "id": "req-1", "method": method, "params": params}


def test_golden_create_request(service: BridgeService) -> None:
    golden = json.loads(Path("testdata/golden_create_request.json").read_text())
    response = service.handle(golden)
    assert response["id"] == "req-1"
    assert response["result"]["sandbox_id"] == "sb-1"


def test_protocol_mismatch_and_domain_required(service: BridgeService) -> None:
    message = request("health", protocol_version="v2")
    assert service.handle(message)["error"]["data"]["class"] == "protocol_mismatch"
    message = request("create", placement_domain_id="")
    assert service.handle(message)["error"]["data"]["class"] == "placement_route_missing"


def test_client_pool_and_sticky_lifecycle(service: BridgeService) -> None:
    created = service.handle(request("create", template_id="tpl-1"))["result"]
    sandbox_id = created["sandbox_id"]
    for method in ("exec", "info", "pause", "connect_resume", "kill"):
        response = service.handle(
            request(method, sandbox_id=sandbox_id, command=["sandbox-bench-agent", "probe", "--json"])
        )
        assert "error" not in response, response
    assert service.handle(request("kill", sandbox_id=sandbox_id))["result"]["deleted"] is True


def test_create_idempotency_does_not_duplicate(service: BridgeService) -> None:
    first = service.handle(request("create", template_id="tpl-1"))
    second = service.handle(request("create", template_id="tpl-1"))
    assert first["result"]["sandbox_id"] == second["result"]["sandbox_id"]
    assert service.sdk.created == 1


def test_sensitive_errors_are_redacted(service: BridgeService) -> None:
    assert "TOP-SECRET" not in sanitize("api_key=TOP-SECRET token=SECRET")
    error = BridgeError("platform_error", "failed api_key=TOP-SECRET")
    assert "TOP-SECRET" not in error.to_dict()["message"]


def test_create_after_kill_provisions_fresh_sandbox(service: BridgeService) -> None:
    # Regression: kill must purge the idempotency cache; a create reusing the
    # key afterwards must not resurrect the deleted sandbox ID.
    first = service.handle(request("create", template_id="tpl-1"))["result"]
    killed = service.handle(request("kill", sandbox_id=first["sandbox_id"]))
    assert killed["result"]["deleted"] is True
    second = service.handle(request("create", template_id="tpl-1"))["result"]
    assert second["sandbox_id"] != first["sandbox_id"]
    assert service.sdk.created == 2


def test_create_after_external_death_provisions_fresh_sandbox(service: BridgeService) -> None:
    # Regression: a cached idempotency entry whose sandbox died without a
    # bridge kill (platform restart, failed cleanup) must not be resurrected;
    # create revalidates liveness and provisions a fresh sandbox instead.
    first = service.handle(request("create", template_id="tpl-1"))["result"]
    # Sandbox dies behind the bridge's back: no kill call, cache entry stays.
    del service.sdk.sandboxes[first["sandbox_id"]]
    second = service.handle(request("create", template_id="tpl-1"))["result"]
    assert second["sandbox_id"] != first["sandbox_id"]
    assert service.sdk.created == 2
    # And the fresh ID is served from cache on the next identical create.
    third = service.handle(request("create", template_id="tpl-1"))["result"]
    assert third["sandbox_id"] == second["sandbox_id"]
    assert service.sdk.created == 2


def test_exec_preserves_600_second_deadline(service: BridgeService) -> None:
    created = service.handle(request("create", template_id="tpl-1"))["result"]
    deadline = (datetime.now(UTC) + timedelta(seconds=600)).isoformat()
    response = service.handle(
        request(
            "exec",
            sandbox_id=created["sandbox_id"],
            command=["sandbox-bench-agent", "workloads", "run", "--json"],
            deadline=deadline,
        )
    )
    assert "error" not in response, response
    timeout = service.sdk.sandboxes[created["sandbox_id"]].commands.timeouts[-1]
    assert timeout is not None
    assert 590 < timeout <= 600
