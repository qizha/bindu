# Kuasar E2B SDK Bridge protocol v1alpha1

The production bridge is a single long-lived Python process using the unmodified upstream `e2b==2.25.1` SDK, pinned from `kuasar-sandbox/docs/sandboxes.md`.

## Transport and handshake

- Newline-delimited JSON-RPC 2.0 over a local Unix-domain socket; the socket mode is `0600`.
- Every request has `jsonrpc`, `id`, `method`, and `params`. `params.protocol_version` must be `v1alpha1`; mismatches return `protocol_mismatch`.
- Operations: `health`, `version`, `create`, `exec`, `info`, `pause`, `connect_resume`, `kill`.
- Every operation includes `request_id`, an explicit `placement_domain_id` (`platform_default` included), an RFC 3339 `deadline`, and `idempotency_key`. Sandbox lifecycle operations also include `sandbox_id`; create includes `template_id`; exec includes a string-array `command`.
- `testdata/golden_create_request.json` is checked by both pytest and Go tests.

## Routing and lifetime

The process configuration supplies each Domain's API URL, E2B domain, headers and an API-key environment-variable reference. Clients are pooled by `(provider_key, placement_domain_id)` and handles by `(placement_domain_id, sandbox_id)`. Operations on one handle are serialized. No request falls back to a default or another Domain.

The Go adapter writes the CreateIntent before calling the bridge and persists the opaque Handle route token and Domain without credentials. Recovery reconnects only in that Domain. The Python process does not assume that a bridge restart deleted any sandbox.

Responses preserve public IDs, exit codes and sanitized diagnostics. Errors carry `error.data.class`, including `timeout`, `capability_unsupported`, `placement_route_missing`, `resource_exhausted` and `cleanup_failed`. API keys, tokens, authorization values and guest credentials are redacted; command contents are not logged.

`exec.duration_ms` is bridge/SDK execution time. It is never Guest TEL: TEL comes only from the Guest Agent's monotonic-clock `task_result.tel_ms`.

For `exec`, the bridge passes the full remaining RFC 3339 `deadline` to `sandbox.commands.run` as its timeout. The Go adapter derives that deadline from `ExecRequest.Timeout` and the guest request carries the same value as `timeout_ms`; the formal WL-MIX v2 configuration uses 600 seconds end to end. There is no bridge-side 120-second cap.

## Run

```bash
python3 -m venv .venv
.venv/bin/pip install -r requirements.txt
PYTHONPATH=src .venv/bin/python -m kuasar_e2b --socket /tmp/sandbox-bench-e2b.sock --config ../../examples/bridge.json
```

The node and its templates are deployed separately. The bridge never starts or modifies Kuasar, Cloud Hypervisor, or the SDK.
