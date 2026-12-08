from __future__ import annotations

from dataclasses import dataclass, field
from typing import Protocol


@dataclass(frozen=True)
class DomainConfig:
    provider_key: str
    placement_domain_id: str
    api_url: str
    api_key: str = field(repr=False)
    domain: str = ""
    headers: dict[str, str] = field(default_factory=dict)


class SDKClient(Protocol):
    def create(self, domain: DomainConfig, template_id: str, timeout: float) -> object: ...

    def connect(self, domain: DomainConfig, sandbox_id: str, timeout: float) -> object: ...


class E2BClient:
    def _options(self, domain: DomainConfig) -> dict[str, object]:
        return {
            "api_url": domain.api_url,
            "api_key": domain.api_key,
            "domain": domain.domain,
            "headers": dict(domain.headers),
        }

    @staticmethod
    def _api_timeout(timeout: float) -> int:
        # Kuasar's control-plane API decodes the create/connect timeout as an
        # integer number of seconds; a JSON float (e.g. 300.0) is rejected
        # with HTTP 400. Coerce at the SDK boundary.
        return max(1, int(timeout))

    def create(self, domain: DomainConfig, template_id: str, timeout: float) -> object:
        from e2b import Sandbox

        return Sandbox.create(template_id, timeout=self._api_timeout(timeout), **self._options(domain))

    def connect(self, domain: DomainConfig, sandbox_id: str, timeout: float) -> object:
        from e2b import Sandbox

        return Sandbox.connect(sandbox_id, timeout=self._api_timeout(timeout), **self._options(domain))
