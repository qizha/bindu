package controller

import (
	"context"

	"sandbox-bench/internal/platform"
)

type Controller struct{ provider platform.SandboxPlatform }

func New(provider platform.SandboxPlatform) *Controller { return &Controller{provider: provider} }
func (c *Controller) CreateSandbox(ctx context.Context, spec platform.SandboxSpec) (platform.SandboxHandle, error) {
	if err := c.provider.Validate(ctx, spec); err != nil {
		return platform.SandboxHandle{}, err
	}
	return c.provider.Create(ctx, spec)
}
func (c *Controller) ProbeSandbox(ctx context.Context, h platform.SandboxHandle) (platform.ProbeResult, error) {
	return c.provider.Probe(ctx, h)
}
func (c *Controller) CleanupSandbox(ctx context.Context, h platform.SandboxHandle) error {
	if err := c.provider.Delete(ctx, h); err != nil {
		return c.provider.ForceCleanup(ctx, h)
	}
	return nil
}
