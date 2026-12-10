package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"

	"sandbox-bench/internal/workload"
)

func defaults() Experiment {
	return Experiment{
		SchemaVersion: "v1alpha1", Seed: 42,
		Workload:   WorkloadConfig{Version: workload.VersionV1},
		Execution:  ExecutionConfig{IndependentRuns: 5, TasksPerCell: 12, WarmupTasks: 2, WarmupRuns: 1, Arrival: "open_loop", RandomizeCellOrder: true, TimeoutSeconds: 600, Mode: "formal"},
		Statistics: StatisticsConfig{ConfidenceLevel: .95, BootstrapSamples: 2000, MinP99Samples: 100},
		Collectors: CollectorConfig{Proc: true, Cgroup: true, Guest: true, Perf: "auto", EBPF: "auto"},
		Storage:    StorageConfig{Mode: "platform_default"}, Cleanup: CleanupConfig{Always: true},
		Guest: GuestConfig{AgentVersion: "v1", MemoryMiB: 4096},
	}
}

func Parse(data []byte) (*Experiment, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	cfg := defaults()
	if err := checkUnknownFields(&document, reflect.TypeOf(cfg), ""); err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("experiment must contain exactly one YAML document")
	}
	if cfg.SchemaVersion != "v1alpha1" {
		return nil, fmt.Errorf("schema_version: unsupported version %q", cfg.SchemaVersion)
	}
	if cfg.SandboxPlatform.DefaultProvider == "" {
		if _, ok := cfg.SandboxPlatform.Providers["kuasar"]; ok || len(cfg.SandboxPlatform.Providers) == 0 {
			cfg.SandboxPlatform.DefaultProvider = "kuasar"
		} else if len(cfg.SandboxPlatform.Providers) == 1 {
			for name := range cfg.SandboxPlatform.Providers {
				cfg.SandboxPlatform.DefaultProvider = name
			}
		} else {
			return nil, errors.New("sandbox_platform.default_provider: required with multiple providers")
		}
	}
	cfg.ResolvedProvider = cfg.ResolvedProviderType()
	return &cfg, nil
}

func checkUnknownFields(node *yaml.Node, typ reflect.Type, path string) error {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return nil
		}
		return checkUnknownFields(node.Content[0], typ, path)
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch node.Kind {
	case yaml.MappingNode:
		if typ.Kind() == reflect.Map {
			for i := 0; i < len(node.Content); i += 2 {
				key := node.Content[i].Value
				child := key
				if path != "" {
					child = path + "." + key
				}
				if err := checkUnknownFields(node.Content[i+1], typ.Elem(), child); err != nil {
					return err
				}
			}
			return nil
		}
		if typ.Kind() != reflect.Struct {
			return nil
		}
		fields := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			tag := strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0]
			if tag == "-" {
				continue
			}
			if tag == "" {
				tag = strings.ToLower(typ.Field(i).Name)
			}
			fields[tag] = typ.Field(i).Type
		}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i].Value
			fieldType, ok := fields[key]
			child := key
			if path != "" {
				child = path + "." + key
			}
			if !ok {
				return fmt.Errorf("unknown field %s", child)
			}
			if err := checkUnknownFields(node.Content[i+1], fieldType, child); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		if typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
			for i, child := range node.Content {
				if err := checkUnknownFields(child, typ.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (c *Experiment) ResolvedProviderType() string {
	if p, ok := c.SandboxPlatform.Providers[c.SandboxPlatform.DefaultProvider]; ok {
		if p.Type != "" {
			return p.Type
		}
	}
	return "kuasar_sandbox"
}
func (c *Experiment) ResolvedYAML() ([]byte, error) { return yaml.Marshal(c) }
func (c *Experiment) ResolvedHash() (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
func Redact(text string) string { return text }
