package neighbor

import (
	"fmt"
	"path/filepath"
)

type StorageDeclaration struct {
	Mode   string `json:"mode"`
	Root   string `json:"root"`
	Device string `json:"device"`
}

type StorageObservation struct {
	Root   string `json:"root"`
	Device string `json:"device"`
}

func ValidateStoragePath(declared StorageDeclaration, observed StorageObservation) error {
	if declared.Mode != "shared" && declared.Mode != "isolated" && declared.Mode != "platform_default" {
		return fmt.Errorf("%w: storage mode %q", ErrInvalidConfig, declared.Mode)
	}
	declaredRoot, err := filepath.Abs(declared.Root)
	if err != nil {
		return err
	}
	observedRoot, err := filepath.Abs(observed.Root)
	if err != nil {
		return err
	}
	if declaredRoot != observedRoot || declared.Device != observed.Device {
		return fmt.Errorf("storage declaration mismatch: declared root/device %s/%s, observed %s/%s", declared.Root, declared.Device, observed.Root, observed.Device)
	}
	return nil
}
