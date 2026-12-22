package catalog

import (
	"context"
	"errors"
	"fmt"
)

// FallbackProvider tries upstream Price Catalog providers in priority order
// (e.g., poe.ninja primary -> poe2scout fallback) and returns the first success.
type FallbackProvider struct {
	providers []Provider
}

// NewFallbackProvider builds a Provider chain that skips nil entries.
func NewFallbackProvider(providers ...Provider) *FallbackProvider {
	filtered := make([]Provider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			filtered = append(filtered, p)
		}
	}
	return &FallbackProvider{providers: filtered}
}

// Fetch attempts each provider sequentially until one returns a valid Snapshot.
// Stops immediately if the caller context is canceled.
func (f *FallbackProvider) Fetch(ctx context.Context, league string) (Snapshot, error) {
	if len(f.providers) == 0 {
		return Snapshot{}, fmt.Errorf("no catalog providers configured")
	}

	var errs []error
	for _, p := range f.providers {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		snap, err := p.Fetch(ctx, league)
		if err == nil {
			return snap, nil
		}
		errs = append(errs, err)
	}
	return Snapshot{}, fmt.Errorf("all catalog providers failed: %w", errors.Join(errs...))
}
