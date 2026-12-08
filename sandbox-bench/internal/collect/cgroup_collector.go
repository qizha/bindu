package collect

import (
	"context"
	"sort"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
)

type CgroupCollector struct {
	reader FileReader
	base   string
	inv    platform.SandboxInventory
	now    func() time.Time
}

func NewCgroupCollector(reader FileReader, base string) *CgroupCollector {
	return &CgroupCollector{reader: reader, base: base, now: time.Now}
}
func (c *CgroupCollector) Name() string { return "cgroup_v2" }
func (c *CgroupCollector) Capabilities(context.Context) (map[string]bool, error) {
	return map[string]bool{"cpu": true, "memory": true, "io": true, "pressure": true, "field_level_unavailable": true}, nil
}
func (c *CgroupCollector) Start(_ context.Context, inv platform.SandboxInventory) error {
	c.inv = inv
	if !inv.Trusted {
		return nil
	}
	if inv.CgroupPath != "" {
		c.base = inv.CgroupPath
	}
	return nil
}
func (c *CgroupCollector) Snapshot(context.Context) ([]domain.MetricSample, error) {
	if !c.inv.Trusted {
		return unavailableHostSamples(c.inv.SandboxID, "trusted cgroup mapping unavailable"), nil
	}
	snapshot, err := ReadCgroupV2(c.reader, c.base)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(snapshot.Metrics))
	for name := range snapshot.Metrics {
		names = append(names, name)
	}
	sort.Strings(names)
	samples := make([]domain.MetricSample, 0, len(names))
	for _, name := range names {
		sample := snapshot.Metrics[name]
		sample.Timestamp = c.now().UTC()
		sample.SandboxID = c.inv.SandboxID
		sample.EntityType = "cgroup"
		sample.EntityID = c.base
		samples = append(samples, sample)
	}
	return samples, nil
}
func (c *CgroupCollector) Events(context.Context) (<-chan domain.MetricSample, error) {
	channel := make(chan domain.MetricSample)
	close(channel)
	return channel, nil
}
func (c *CgroupCollector) Close(context.Context) error { return nil }
