package collect

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sandbox-bench/internal/domain"
)

type FileReader interface{ ReadFile(string) ([]byte, error) }
type ReaderFunc func(string) ([]byte, error)

func (f ReaderFunc) ReadFile(path string) ([]byte, error) { return f(path) }

type OSReader struct{ Root string }

func (r OSReader) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(filepath.Join(r.Root, strings.TrimPrefix(path, "/")))
}

type ProcessSample struct {
	PID, TID, Threads                                int
	UTime, STime, RSSPages, MinorFaults, MajorFaults uint64
	CPUsAllowed, MemsAllowed                         []int
	Status                                           string
	Metrics                                          []domain.MetricSample
}

func unavailableProcess(status string, err error) ProcessSample {
	return ProcessSample{Status: status, Metrics: []domain.MetricSample{{Source: "proc", MetricName: "process", Quality: domain.QualityUnavailable, Error: err.Error()}}}
}
func ReadProcess(r FileReader, pid, tid string) (ProcessSample, error) {
	statusPath := "/proc/" + pid + "/status"
	tidStatusPath := "/proc/" + pid + "/task/" + tid + "/status"
	statPath := "/proc/" + pid + "/task/" + tid + "/stat"
	statusData, err := r.ReadFile(statusPath)
	if err != nil {
		return processReadError(err), nil
	}
	tidStatus, err := r.ReadFile(tidStatusPath)
	if err != nil {
		return processReadError(err), nil
	}
	statData, err := r.ReadFile(statPath)
	if err != nil {
		return processReadError(err), nil
	}
	mainFields := parseStatus(statusData)
	tidFields := parseStatus(tidStatus)
	p := ProcessSample{Status: "running", PID: mainFields["Pid"], Threads: mainFields["Threads"], TID: tidFields["Pid"]}
	p.CPUsAllowed, err = ParseCPUList(tidFieldsText(tidStatus, "Cpus_allowed_list"))
	if err != nil {
		return p, err
	}
	p.MemsAllowed, err = ParseCPUList(tidFieldsText(tidStatus, "Mems_allowed_list"))
	if err != nil {
		return p, err
	}
	close := strings.LastIndex(string(statData), ") ")
	if close < 0 {
		return p, errors.New("invalid proc stat: missing command terminator")
	}
	fields := strings.Fields(string(statData)[close+2:])
	if len(fields) < 22 {
		return p, errors.New("invalid proc stat: field variation or truncated file")
	}
	values := []struct {
		target *uint64
		index  int
	}{{&p.MinorFaults, 7}, {&p.MajorFaults, 9}, {&p.UTime, 11}, {&p.STime, 12}, {&p.RSSPages, 21}}
	for _, v := range values {
		*v.target, err = strconv.ParseUint(fields[v.index], 10, 64)
		if err != nil {
			return p, fmt.Errorf("invalid proc stat field: %w", err)
		}
	}
	p.Metrics = []domain.MetricSample{MeasuredMetric("process.cpu_ticks", float64(p.UTime+p.STime), "ticks"), MeasuredMetric("process.rss_pages", float64(p.RSSPages), "pages"), MeasuredMetric("process.minor_faults", float64(p.MinorFaults), "count"), MeasuredMetric("process.major_faults", float64(p.MajorFaults), "count")}
	return p, nil
}
func processReadError(err error) ProcessSample {
	status := "unavailable"
	if errors.Is(err, fs.ErrNotExist) {
		status = "terminated"
	}
	return unavailableProcess(status, err)
}
func parseStatus(data []byte) map[string]int {
	out := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) == 0 {
			continue
		}
		value, _ := strconv.Atoi(fields[0])
		out[parts[0]] = value
	}
	return out
}
func tidFieldsText(data []byte, key string) string {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, key+":") {
			return strings.TrimSpace(strings.TrimPrefix(line, key+":"))
		}
	}
	return ""
}
func ParseCPUList(text string) ([]int, error) {
	if text == "" {
		return nil, errors.New("empty CPU or NUMA list")
	}
	set := map[int]bool{}
	for _, part := range strings.Split(text, ",") {
		bounds := strings.Split(part, "-")
		start, err := strconv.Atoi(bounds[0])
		if err != nil {
			return nil, err
		}
		end := start
		if len(bounds) == 2 {
			end, err = strconv.Atoi(bounds[1])
			if err != nil {
				return nil, err
			}
		}
		if len(bounds) > 2 || end < start {
			return nil, errors.New("invalid CPU range")
		}
		for i := start; i <= end; i++ {
			set[i] = true
		}
	}
	out := make([]int, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Ints(out)
	return out, nil
}
func MeasuredMetric(name string, value float64, unit string) domain.MetricSample {
	return domain.MetricSample{Source: "proc", MetricName: name, Value: &value, Unit: unit, Quality: domain.QualityMeasured}
}
func NewUnavailableMetric(name string, quality domain.Quality, reason string) domain.MetricSample {
	return domain.MetricSample{MetricName: name, Quality: quality, Error: reason}
}

type CgroupSnapshot struct {
	Metrics                map[string]domain.MetricSample
	CPUSetCPUs, CPUSetMEMs string
}

func ReadCgroupV2(r FileReader, base string) (CgroupSnapshot, error) {
	snapshot := CgroupSnapshot{Metrics: map[string]domain.MetricSample{}}
	cpuPath := filepath.Join(base, "cpu.stat")
	data, err := r.ReadFile(cpuPath)
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			value, parseErr := strconv.ParseFloat(fields[1], 64)
			if parseErr != nil {
				return snapshot, parseErr
			}
			name := "cpu." + fields[0]
			snapshot.Metrics[name] = domain.MetricSample{Source: "cgroup", MetricName: name, Value: &value, Quality: domain.QualityMeasured}
		}
	} else {
		snapshot.Metrics["cpu.stat"] = domain.MetricSample{Source: "cgroup", MetricName: "cpu.stat", Quality: domain.QualityUnavailable, Error: err.Error()}
	}
	memoryPath := filepath.Join(base, "memory.current")
	data, err = r.ReadFile(memoryPath)
	if err != nil {
		snapshot.Metrics["memory.current"] = domain.MetricSample{Source: "cgroup", MetricName: "memory.current", Quality: domain.QualityUnavailable, Error: err.Error()}
	} else {
		value, parseErr := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
		if parseErr != nil {
			return snapshot, parseErr
		}
		snapshot.Metrics["memory.current"] = domain.MetricSample{Source: "cgroup", MetricName: "memory.current", Value: &value, Quality: domain.QualityMeasured}
	}
	snapshot.CPUSetCPUs = readOptionalString(r, filepath.Join(base, "cpuset.cpus"))
	snapshot.CPUSetMEMs = readOptionalString(r, filepath.Join(base, "cpuset.mems"))
	for _, name := range []string{"cpu.pressure", "memory.pressure", "io.pressure"} {
		data, err := r.ReadFile(filepath.Join(base, name))
		if err != nil {
			snapshot.Metrics[name] = domain.MetricSample{Source: "cgroup", MetricName: name, Quality: domain.QualityUnavailable, Error: err.Error()}
			continue
		}
		state := ""
		for _, field := range strings.Fields(string(data)) {
			if field == "some" || field == "full" {
				state = field
				continue
			}
			parts := strings.SplitN(field, "=", 2)
			if len(parts) != 2 {
				continue
			}
			value, parseErr := strconv.ParseFloat(parts[1], 64)
			if parseErr != nil {
				continue
			}
			metricName := name + "." + state + "." + parts[0]
			snapshot.Metrics[metricName] = domain.MetricSample{Source: "cgroup", MetricName: metricName, Value: &value, Quality: domain.QualityMeasured}
		}
	}
	for _, name := range []string{"memory.stat", "memory.events", "cpu.max", "memory.max", "io.stat"} {
		data, err := r.ReadFile(filepath.Join(base, name))
		if err != nil {
			snapshot.Metrics[name] = domain.MetricSample{Source: "cgroup", MetricName: name, Quality: domain.QualityUnavailable, Error: err.Error()}
			continue
		}
		if name == "cpu.max" || name == "memory.max" {
			value := strings.TrimSpace(string(data))
			snapshot.Metrics[name] = domain.MetricSample{Source: "cgroup", MetricName: name, Labels: map[string]string{"value": value}, Quality: domain.QualityMeasured}
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if name == "io.stat" && len(fields) > 1 {
				device := fields[0]
				for _, field := range fields[1:] {
					parts := strings.SplitN(field, "=", 2)
					if len(parts) != 2 {
						continue
					}
					value, parseErr := strconv.ParseFloat(parts[1], 64)
					if parseErr != nil {
						continue
					}
					metricName := "io." + device + "." + parts[0]
					snapshot.Metrics[metricName] = domain.MetricSample{Source: "cgroup", MetricName: metricName, Value: &value, Quality: domain.QualityMeasured}
				}
				continue
			}
			if len(fields) != 2 {
				continue
			}
			value, parseErr := strconv.ParseFloat(fields[1], 64)
			if parseErr != nil {
				continue
			}
			metricName := name + "." + fields[0]
			snapshot.Metrics[metricName] = domain.MetricSample{Source: "cgroup", MetricName: metricName, Value: &value, Quality: domain.QualityMeasured}
		}
	}
	return snapshot, nil
}
func readOptionalString(r FileReader, path string) string {
	data, err := r.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

var numaPagePattern = regexp.MustCompile(`\bN([0-9]+)=([0-9]+)\b`)

func ParseNUMAMaps(r FileReader, path string) (map[int]uint64, error) {
	data, err := r.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pages := map[int]uint64{}
	matches := numaPagePattern.FindAllStringSubmatch(string(data), -1)
	if len(matches) == 0 {
		return nil, errors.New("numa_maps contains no page fields")
	}
	for _, match := range matches {
		node, _ := strconv.Atoi(match[1])
		count, _ := strconv.ParseUint(match[2], 10, 64)
		pages[node] += count
	}
	return pages, nil
}

type NUMAEvidenceInput struct {
	RequestedMode                                                                              string
	DeclaredCPUNodes, DeclaredMemoryNodes, ProcessCPUNodes, ProcessMemoryNodes, CgroupCPUNodes []int
	GuestPages                                                                                 map[int]uint64
}
type NUMAEvidence struct {
	Verification       domain.NUMAVerification
	ActualMode, Reason string
	GuestPages         map[int]uint64
}

func sameNodes(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[int]bool{}
	for _, v := range a {
		set[v] = true
	}
	for _, v := range b {
		if !set[v] {
			return false
		}
	}
	return true
}
func VerifyNUMAEvidence(in NUMAEvidenceInput) NUMAEvidence {
	evidence := NUMAEvidence{Verification: domain.NUMAVerificationConfiguredUnverified, ActualMode: "unverified", GuestPages: in.GuestPages}
	if !sameNodes(in.DeclaredCPUNodes, in.ProcessCPUNodes) || !sameNodes(in.DeclaredMemoryNodes, in.ProcessMemoryNodes) || !sameNodes(in.DeclaredCPUNodes, in.CgroupCPUNodes) {
		evidence.Reason = "declared, process and cgroup masks differ"
		return evidence
	}
	if len(in.GuestPages) == 0 {
		evidence.Reason = "Guest RAM page evidence missing"
		return evidence
	}
	for node, count := range in.GuestPages {
		if count == 0 || !contains(in.DeclaredMemoryNodes, node) {
			evidence.Reason = "Guest RAM pages violate declared memory nodes"
			return evidence
		}
	}
	for _, node := range in.DeclaredMemoryNodes {
		if in.GuestPages[node] == 0 {
			evidence.Reason = "Guest RAM pages missing on a declared node"
			return evidence
		}
	}
	evidence.Verification = domain.NUMAVerificationGuestMemoryVerified
	evidence.ActualMode = in.RequestedMode
	return evidence
}
func contains(values []int, want int) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
