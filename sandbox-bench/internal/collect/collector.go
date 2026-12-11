package collect

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
)

type Collector interface {
	Name() string
	Capabilities(context.Context) (map[string]bool, error)
	Start(context.Context, platform.SandboxInventory) error
	Snapshot(context.Context) ([]domain.MetricSample, error)
	Events(context.Context) (<-chan domain.MetricSample, error)
	Close(context.Context) error
}

type ProcCollector struct {
	reader FileReader
	inv    platform.SandboxInventory
	now    func() time.Time
}

func NewProcCollector(reader FileReader) *ProcCollector {
	return &ProcCollector{reader: reader, now: time.Now}
}
func (c *ProcCollector) Name() string { return "host_proc" }
func (c *ProcCollector) Capabilities(context.Context) (map[string]bool, error) {
	return map[string]bool{"process_cpu": true, "process_memory": true, "trusted_mapping_required": true}, nil
}
func (c *ProcCollector) Start(_ context.Context, inv platform.SandboxInventory) error {
	c.inv = inv
	return nil
}
func (c *ProcCollector) Snapshot(context.Context) ([]domain.MetricSample, error) {
	if !c.inv.Trusted || len(c.inv.PID) == 0 {
		return unavailableHostSamples(c.inv.SandboxID, "trusted sandbox mapping unavailable"), nil
	}
	var samples []domain.MetricSample
	for index, pid := range c.inv.PID {
		tid := pid
		if index < len(c.inv.TIDs) {
			tid = c.inv.TIDs[index]
		}
		process, err := ReadProcess(c.reader, strconv.Itoa(pid), strconv.Itoa(tid))
		if err != nil {
			return nil, err
		}
		for _, sample := range process.Metrics {
			sample.Timestamp = c.now().UTC()
			sample.SandboxID = c.inv.SandboxID
			sample.EntityType = "process"
			sample.EntityID = fmt.Sprintf("%d/%d", pid, tid)
			if process.Status == "terminated" {
				sample.Error = "terminated: " + sample.Error
			}
			samples = append(samples, sample)
		}
	}
	return samples, nil
}
func (c *ProcCollector) Events(context.Context) (<-chan domain.MetricSample, error) {
	channel := make(chan domain.MetricSample)
	close(channel)
	return channel, nil
}
func (c *ProcCollector) Close(context.Context) error { return nil }

func unavailableHostSamples(sandboxID, reason string) []domain.MetricSample {
	var samples []domain.MetricSample
	for _, name := range []string{"host.cpu", "host.memory", "host.io"} {
		samples = append(samples, domain.MetricSample{Timestamp: time.Now().UTC(), SandboxID: sandboxID, Source: "host.proc", EntityType: "sandbox", EntityID: sandboxID, MetricName: name, Quality: domain.QualityUnavailable, Error: reason})
	}
	return samples
}

type GuestCollector struct {
	reader FileReader
	inv    platform.SandboxInventory
	now    func() time.Time
}

func NewGuestCollector(reader FileReader) *GuestCollector {
	return &GuestCollector{reader: reader, now: time.Now}
}
func (c *GuestCollector) Name() string { return "guest_proc" }
func (c *GuestCollector) Capabilities(context.Context) (map[string]bool, error) {
	return map[string]bool{"cpu": true, "memory": true, "pressure": true, "block": true, "perf": false, "ebpf": false}, nil
}
func (c *GuestCollector) Start(_ context.Context, inv platform.SandboxInventory) error {
	c.inv = inv
	return nil
}
func (c *GuestCollector) Snapshot(context.Context) ([]domain.MetricSample, error) {
	var samples []domain.MetricSample
	add := func(name string, value *float64, unit string, quality domain.Quality, reason string) {
		samples = append(samples, domain.MetricSample{Timestamp: c.now().UTC(), SandboxID: c.inv.SandboxID, Source: "guest.proc", EntityType: "guest", EntityID: c.inv.SandboxID, MetricName: name, Value: value, Unit: unit, Quality: quality, Error: reason})
	}
	readNumber := func(path, key, metric string) {
		data, err := c.reader.ReadFile(path)
		if err != nil {
			add(metric, nil, "", domain.QualityUnavailable, err.Error())
			return
		}
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == key {
				value, err := strconv.ParseFloat(fields[1], 64)
				if err != nil {
					add(metric, nil, "", domain.QualityUnavailable, err.Error())
					return
				}
				unit := ""
				if len(fields) > 2 {
					unit = fields[2]
				}
				add(metric, &value, unit, domain.QualityMeasured, "")
				return
			}
		}
		add(metric, nil, "", domain.QualityUnavailable, key+" missing")
	}
	for _, item := range []struct{ key, metric string }{{"MemTotal:", "guest.mem_total_kib"}, {"MemAvailable:", "guest.mem_available_kib"}, {"Dirty:", "guest.dirty_kib"}} {
		readNumber("/proc/meminfo", item.key, item.metric)
	}
	if data, err := c.reader.ReadFile("/proc/stat"); err != nil {
		add("guest.cpu_ticks", nil, "ticks", domain.QualityUnavailable, err.Error())
	} else if firstLine, _, _ := strings.Cut(string(data), "\n"); len(strings.Fields(firstLine)) >= 5 && strings.Fields(firstLine)[0] == "cpu" {
		fields := strings.Fields(firstLine)
		var total float64
		vals := make([]float64, len(fields)-1)
		valid := true
		for i, field := range fields[1:] {
			value, err := strconv.ParseFloat(field, 64)
			if err != nil {
				valid = false
				break
			}
			vals[i] = value
			total += value
		}
		if valid {
			add("guest.cpu_ticks", &total, "ticks", domain.QualityMeasured, "")
			at := func(i int) float64 {
				if i < len(vals) {
					return vals[i]
				}
				return 0
			}
			user, system, iowait := at(0)+at(1), at(2)+at(5)+at(6), at(4)
			add("guest.cpu_user_ticks", &user, "ticks", domain.QualityMeasured, "")
			add("guest.cpu_system_ticks", &system, "ticks", domain.QualityMeasured, "")
			add("guest.cpu_iowait_ticks", &iowait, "ticks", domain.QualityMeasured, "")
		} else {
			add("guest.cpu_ticks", nil, "ticks", domain.QualityUnavailable, "invalid /proc/stat")
		}
	} else {
		add("guest.cpu_ticks", nil, "ticks", domain.QualityUnavailable, "invalid /proc/stat")
	}
	for _, item := range []struct{ key, metric string }{{"pgfault", "guest.page_faults"}, {"pgmajfault", "guest.major_faults"}} {
		readNumber("/proc/vmstat", item.key, item.metric)
	}
	for _, resource := range []string{"cpu", "memory", "io"} {
		data, err := c.reader.ReadFile("/proc/pressure/" + resource)
		if err != nil {
			for _, metric := range []string{
				"guest.psi_" + resource + "_some_avg10", "guest.psi_" + resource + "_some_total_us",
				"guest.psi_" + resource + "_full_avg10", "guest.psi_" + resource + "_full_total_us",
			} {
				add(metric, nil, "", domain.QualityUnavailable, err.Error())
			}
			continue
		}
		seen := map[string]bool{}
		hasFullLine := false
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 0 || (fields[0] != "some" && fields[0] != "full") {
				continue
			}
			kind := fields[0]
			if kind == "full" {
				hasFullLine = true
			}
			for _, kv := range fields[1:] {
				key, raw, ok := strings.Cut(kv, "=")
				if !ok || (key != "avg10" && key != "total") {
					continue
				}
				value, err := strconv.ParseFloat(raw, 64)
				if err != nil {
					continue
				}
				if key == "avg10" {
					add("guest.psi_"+resource+"_"+kind+"_avg10", &value, "percent", domain.QualityMeasured, "")
					seen[kind+"_avg10"] = true
				} else {
					add("guest.psi_"+resource+"_"+kind+"_total_us", &value, "us", domain.QualityMeasured, "")
					seen[kind+"_total"] = true
				}
			}
		}
		for _, item := range []struct{ key, metric, unit string }{
			{"some_avg10", "guest.psi_" + resource + "_some_avg10", "percent"},
			{"some_total", "guest.psi_" + resource + "_some_total_us", "us"},
			{"full_avg10", "guest.psi_" + resource + "_full_avg10", "percent"},
			{"full_total", "guest.psi_" + resource + "_full_total_us", "us"},
		} {
			if !seen[item.key] {
				if strings.HasPrefix(item.key, "full_") && !hasFullLine {
					continue
				}
				add(item.metric, nil, item.unit, domain.QualityUnavailable, item.key+" missing")
			}
		}
	}
	data, err := c.reader.ReadFile("/proc/diskstats")
	if err != nil {
		add("guest.diskstats", nil, "", domain.QualityUnavailable, err.Error())
	} else {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 14 {
				continue
			}
			for _, item := range []struct {
				index  int
				metric string
			}{{3, "reads"}, {4, "sectors_read"}, {7, "writes"}, {8, "sectors_written"}, {12, "io_ms"}} {
				value, _ := strconv.ParseFloat(fields[item.index], 64)
				add("guest.disk."+fields[2]+"."+item.metric, &value, "count", domain.QualityMeasured, "")
			}
		}
	}
	return samples, nil
}
func (c *GuestCollector) Events(context.Context) (<-chan domain.MetricSample, error) {
	channel := make(chan domain.MetricSample)
	close(channel)
	return channel, nil
}
func (c *GuestCollector) Close(context.Context) error { return nil }

type RunValidity struct {
	CoreCollector bool     `json:"core_collector"`
	Valid         bool     `json:"valid"`
	Degraded      bool     `json:"degraded"`
	Gaps          []string `json:"gaps"`
}

func (v *RunValidity) Observe(name string, err error, core bool) {
	if err == nil {
		return
	}
	v.Gaps = append(v.Gaps, name+": "+err.Error())
	v.Degraded = true
	if core {
		v.Valid = false
	}
}

type Overhead struct {
	Disabled, Enabled time.Duration `json:",inline"`
	Percent           float64       `json:"percent"`
	Conclusion        string        `json:"conclusion"`
}

func CollectionOverhead(disabled, enabled time.Duration) Overhead {
	overhead := Overhead{Disabled: disabled, Enabled: enabled, Conclusion: "measured collection overhead; not a hardware benchmark"}
	if disabled > 0 {
		overhead.Percent = float64(enabled-disabled) / float64(disabled) * 100
	}
	return overhead
}
