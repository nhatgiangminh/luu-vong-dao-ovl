package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
)

// Service manages the local Price Catalog JSON cache and O(1) in-memory lookup index.
type Service struct {
	dataDir   string
	provider  Provider
	refreshMu sync.Mutex

	mu            sync.RWMutex
	snapshot      Snapshot
	byName        map[string]Entry
	uniquesByBase map[string][]Entry
}

// NewService creates a Price Catalog service backed by dataDir and provider.
func NewService(dataDir string, provider Provider) *Service {
	return &Service{
		dataDir:       dataDir,
		provider:      provider,
		byName:        make(map[string]Entry),
		uniquesByBase: make(map[string][]Entry),
	}
}

// CachePath returns the JSON snapshot path for league inside dataDir.
func (s *Service) CachePath(league string) string {
	return filepath.Join(s.dataDir, "catalog_"+sanitizeLeagueFile(league)+".json")
}

// LoadCached loads a persisted Price Catalog for league into memory at startup.
// Missing cache files on first launch return nil with an empty index.
func (s *Service) LoadCached(league string) error {
	data, err := os.ReadFile(s.CachePath(league))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read cached catalog: %w", err)
	}

	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("decode cached catalog: %w", err)
	}

	s.applySnapshot(snap)
	return nil
}

// Refresh fetches a fresh Price Catalog for league from the configured provider,
// persists it atomically to disk, and swaps the in-memory index.
func (s *Service) Refresh(ctx context.Context, league string) (Snapshot, error) {
	if s.provider == nil {
		return Snapshot{}, fmt.Errorf("catalog provider is not configured")
	}

	// Serialize refreshes so rapid tray clicks never race on temp files or duplicate fetches.
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	snap, err := s.provider.Fetch(ctx, league)
	if err != nil {
		return Snapshot{}, err
	}

	if err := s.persist(snap); err != nil {
		return Snapshot{}, err
	}
	s.applySnapshot(snap)
	return snap, nil
}

// Lookup resolves a parsed Item Snapshot from memory in O(1) time without network I/O.
func (s *Service) Lookup(parsed item.Snapshot) LookupResult {
	stack := parsed.StackSize
	if stack <= 0 {
		stack = 1
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	// Unidentified Unique items only expose their BaseType, so look up all Uniques sharing that base.
	if parsed.Category == item.CategoryUnique && parsed.Unidentified {
		return s.lookupUnidentifiedUniqueLocked(parsed.BaseType, stack)
	}

	// Uncut Gems carry distinct prices per gem level; try the level-qualified name first.
	if parsed.Category == item.CategoryUncutGem && parsed.GemLevel > 0 {
		levelKey := normalizeKey(fmt.Sprintf("%s (Level %d)", parsed.Name, parsed.GemLevel))
		if entry, ok := s.byName[levelKey]; ok {
			return LookupResult{
				Found:        true,
				Name:         entry.Name,
				UnitExalted:  entry.ExaltedValue,
				TotalExalted: entry.ExaltedValue * float64(stack),
				StackSize:    stack,
			}
		}
	}

	// Standard exact-name lookup covering currencies, fragments, runes, soul cores, essences,
	// catalysts, omens, identified uniques, and level-agnostic uncut gems.
	if entry, ok := s.byName[normalizeKey(parsed.Name)]; ok {
		return LookupResult{
			Found:        true,
			Name:         entry.Name,
			UnitExalted:  entry.ExaltedValue,
			TotalExalted: entry.ExaltedValue * float64(stack),
			StackSize:    stack,
		}
	}

	return LookupResult{Found: false, Name: parsed.Name, StackSize: stack}
}

func (s *Service) lookupUnidentifiedUniqueLocked(baseType string, stack int) LookupResult {
	candidates := s.uniquesByBase[normalizeKey(baseType)]
	if len(candidates) == 0 {
		return LookupResult{Found: false, Name: baseType, StackSize: stack}
	}

	// Single unique on this base type resolves directly to that unique's exact valuation.
	if len(candidates) == 1 {
		only := candidates[0]
		return LookupResult{
			Found:          true,
			Name:           only.Name,
			UnitExalted:    only.ExaltedValue,
			TotalExalted:   only.ExaltedValue * float64(stack),
			StackSize:      stack,
			MatchedByBase:  true,
			BaseMinExalted: only.ExaltedValue,
			BaseMaxExalted: only.ExaltedValue,
			BaseCandidates: 1,
		}
	}

	// Multiple uniques share this base type: report the min–max valuation band.
	minVal, maxVal := candidates[0].ExaltedValue, candidates[0].ExaltedValue
	for _, c := range candidates[1:] {
		if c.ExaltedValue < minVal {
			minVal = c.ExaltedValue
		}
		if c.ExaltedValue > maxVal {
			maxVal = c.ExaltedValue
		}
	}
	return LookupResult{
		Found:          true,
		Name:           baseType,
		UnitExalted:    minVal,
		TotalExalted:   minVal * float64(stack),
		StackSize:      stack,
		MatchedByBase:  true,
		BaseMinExalted: minVal,
		BaseMaxExalted: maxVal,
		BaseCandidates: len(candidates),
	}
}

// Rates returns the active cross-currency conversion ratios.
func (s *Service) Rates() Rates {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot.Rates
}

// UpdatedAt returns the timestamp of the loaded Price Catalog snapshot (zero if none loaded).
func (s *Service) UpdatedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot.UpdatedAt
}

// EntryCount returns the number of indexed entries currently held in memory.
func (s *Service) EntryCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.byName)
}

func (s *Service) applySnapshot(snap Snapshot) {
	byName := make(map[string]Entry, len(snap.Entries))
	uniquesByBase := make(map[string][]Entry)

	for _, entry := range snap.Entries {
		key := normalizeKey(entry.Name)
		if key == "" {
			continue
		}
		byName[key] = entry

		if entry.BaseType != "" && strings.HasPrefix(strings.ToLower(entry.Category), "unique") {
			baseKey := normalizeKey(entry.BaseType)
			uniquesByBase[baseKey] = append(uniquesByBase[baseKey], entry)
		}
	}

	s.mu.Lock()
	s.snapshot = snap
	s.byName = byName
	s.uniquesByBase = uniquesByBase
	s.mu.Unlock()
}

func (s *Service) persist(snap Snapshot) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return fmt.Errorf("create catalog dir: %w", err)
	}
	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encode catalog: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(s.dataDir, "catalog-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp catalog: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp catalog: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp catalog: %w", err)
	}
	if err := os.Rename(tmpPath, s.CachePath(snap.League)); err != nil {
		return fmt.Errorf("replace catalog file: %w", err)
	}
	cleanup = false
	return nil
}

func normalizeKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func sanitizeLeagueFile(league string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(league)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "standard"
	}
	return b.String()
}
