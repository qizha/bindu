package guest

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"sandbox-bench/internal/neighbor"
)

func runMixedNeighbor(ctx context.Context, req Request, root string, managed *managedNeighbor) error {
	if len(req.Components) < 2 {
		return fmt.Errorf("%w: mixed requires at least two calibrated components", neighbor.ErrUnsupported)
	}
	seen := map[string]bool{}
	for _, component := range req.Components {
		if component.Kind == "" || component.Kind == "mixed" || seen[component.Kind] {
			return fmt.Errorf("%w: invalid mixed component %q", neighbor.ErrUnsupported, component.Kind)
		}
		seen[component.Kind] = true
	}
	mixedCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type componentResult struct {
		index int
		err   error
	}
	done := make(chan componentResult, len(req.Components))
	children := make([]*managedNeighbor, len(req.Components))
	var wg sync.WaitGroup
	for i, component := range req.Components {
		child := &managedNeighbor{id: managed.id + "-" + safeName(component.Kind), kind: component.Kind}
		children[i] = child
		componentRequest := req
		componentRequest.NeighborKind = component.Kind
		componentRequest.Parameters = component.Parameters
		componentRequest.Components = nil
		wg.Add(1)
		go func(index int, request Request) {
			defer wg.Done()
			err := runNeighbor(mixedCtx, request, filepath.Join(root, safeName(request.NeighborKind)), child)
			done <- componentResult{index: index, err: err}
		}(i, componentRequest)
	}
	defer wg.Wait()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	remaining := len(children)
	errs := make([]error, len(children))
	for remaining > 0 {
		select {
		case <-ctx.Done():
			return nil
		case result := <-done:
			remaining--
			errs[result.index] = result.err
			if result.err != nil {
				cancel()
			}
		case <-ticker.C:
			publishMixedVector(children, managed)
		}
	}
	publishMixedVector(children, managed)
	return errors.Join(errs...)
}

func publishMixedVector(children []*managedNeighbor, parent *managedNeighbor) {
	combined := map[string]float64{}
	for _, child := range children {
		child.mu.RLock()
		if child.vector == nil {
			child.mu.RUnlock()
			return
		}
		for name, value := range child.vector {
			combined[name] += value
		}
		child.mu.RUnlock()
	}
	parent.setVector(combined)
}
