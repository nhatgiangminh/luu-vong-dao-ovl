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
	now       func() time.Time
	refreshMu sync.Mutex

	mu            sync.RWMutex
	activeLeague  string
	snapshot      Snapshot
	byName        map[string][]Entry
	uniquesByBase map[string][]Entry
}

// NewService creates a Price Catalog service backed by dataDir and provider.
// When now is nil, time.Now is used to timestamp refreshed snapshots.
func NewService(dataDir string, provider Provider, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		dataDir:       dataDir,
		provider:      provider,
		now:           now,
		byName:        make(map[string][]Entry),
		uniquesByBase: make(map[string][]Entry),
	}
}

// CachePath returns the JSON snapshot path for league inside dataDir.
func (s *Service) CachePath(league string) string {
	return filepath.Join(s.dataDir, "catalog_"+sanitizeLeagueFile(league)+".json")
}

// LoadCached loads a persisted Price Catalog for league into memory at startup or on league change.
// Missing or unreadable cache files reset the in-memory index to league so prices from a previous
// league are never served after switching leagues.
func (s *Service) LoadCached(league string) error {
	data, err := os.ReadFile(s.CachePath(league))
	if err != nil {
		s.resetActiveLeague(league)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read cached catalog: %w", err)
	}

	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		s.resetActiveLeague(league)
		return fmt.Errorf("decode cached catalog: %w", err)
	}
	if strings.TrimSpace(snap.League) == "" {
		snap.League = strings.TrimSpace(league)
	}

	s.applySnapshot(snap, true)
	return nil
}

// Refresh fetches a fresh Price Catalog for league from the configured provider,
// persists it atomically to disk, and swaps the in-memory index only if league is still active.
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
	snap.UpdatedAt = s.now().UTC()

	if err := s.persist(snap); err != nil {
		return Snapshot{}, err
	}
	// Do not clobber RAM if the user switched to another league while this HTTP fetch was in flight.
	s.applySnapshot(snap, false)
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
		if entries := s.byName[levelKey]; len(entries) > 0 {
			return summarizeExactEntries(entries, stack)
		}
	}

	// Standard exact-name lookup covering currencies, fragments, runes, soul cores, essences,
	// catalysts, omens, lineage support gems, idols, tablets, identified uniques, and uncut gems.
	nameKey := normalizeKey(parsed.Name)
	if entries := s.byName[nameKey]; len(entries) > 0 {
		return summarizeExactEntries(entries, stack)
	}

	// Cross-patch Tablet alias fallback ("Breach Precursor Tablet" <-> "Breach Tablet") so
	// both PoE2 0.1-0.3 and 0.4+ clipboard names match cleanly across poe.ninja and poe2scout.
	if parsed.Category == item.CategoryTablet {
		if altKey := alternateTabletKey(nameKey); altKey != "" {
			if entries := s.byName[altKey]; len(entries) > 0 {
				return summarizeExactEntries(entries, stack)
			}
		}
	}

	return LookupResult{Found: false, Name: parsed.Name, StackSize: stack}
}

func alternateTabletKey(nameKey string) string {
	if strings.Contains(nameKey, " precursor tablet") {
		return strings.Replace(nameKey, " precursor tablet", " tablet", 1)
	}
	if strings.HasSuffix(nameKey, " tablet") {
		return strings.TrimSuffix(nameKey, " tablet") + " precursor tablet"
	}
	return ""
}

// summarizeExactEntries aggregates one or more catalog rows sharing the exact same item name
// so multi-variant Uniques expose their full min–max price band instead of an arbitrary row.
func summarizeExactEntries(entries []Entry, stack int) LookupResult {
	minVal, maxVal := entries[0].ExaltedValue, entries[0].ExaltedValue
	for _, e := range entries[1:] {
		if e.ExaltedValue < minVal {
			minVal = e.ExaltedValue
		}
		if e.ExaltedValue > maxVal {
			maxVal = e.ExaltedValue
		}
	}
	return LookupResult{
		Found:        true,
		Name:         entries[0].Name,
		UnitExalted:  minVal,
		TotalExalted: minVal * float64(stack),
		StackSize:    stack,
		MinExalted:   minVal * float64(stack),
		MaxExalted:   maxVal * float64(stack),
	}
}

func (s *Service) lookupUnidentifiedUniqueLocked(baseType string, stack int) LookupResult {
	candidates := s.uniquesByBase[normalizeKey(baseType)]
	if len(candidates) == 0 {
		return LookupResult{Found: false, Name: baseType, StackSize: stack}
	}

	// Count distinct Unique names on this base (poe.ninja can emit multiple variant rows for
	// the same Unique, e.g., jewel/relic variants) while tracking the full min–max price band.
	distinct := make(map[string]struct{}, len(candidates))
	minVal, maxVal := candidates[0].ExaltedValue, candidates[0].ExaltedValue
	for _, c := range candidates {
		distinct[normalizeKey(c.Name)] = struct{}{}
		if c.ExaltedValue < minVal {
			minVal = c.ExaltedValue
		}
		if c.ExaltedValue > maxVal {
			maxVal = c.ExaltedValue
		}
	}

	name := baseType
	if len(distinct) == 1 {
		name = candidates[0].Name
	}

	return LookupResult{
		Found:          true,
		Name:           name,
		UnitExalted:    minVal,
		TotalExalted:   minVal * float64(stack),
		StackSize:      stack,
		MatchedByBase:  true,
		MinExalted:     minVal,
		MaxExalted:     maxVal,
		BaseCandidates: len(distinct),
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

// Source returns the upstream source name of the loaded Price Catalog snapshot (e.g., "poe.ninja", "poe2scout").
func (s *Service) Source() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot.Source
}

// EntryCount returns the number of indexed entries currently held in memory.
func (s *Service) EntryCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.byName)
}

// Snapshot returns a read-only copy of the currently loaded Price Catalog snapshot.
func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := s.snapshot
	if len(s.snapshot.Entries) > 0 {
		snap.Entries = make([]Entry, len(s.snapshot.Entries))
		copy(snap.Entries, s.snapshot.Entries)
	}
	return snap
}

func (s *Service) resetActiveLeague(league string) {
	s.mu.Lock()
	s.activeLeague = strings.TrimSpace(league)
	s.snapshot = Snapshot{League: s.activeLeague}
	s.byName = make(map[string][]Entry)
	s.uniquesByBase = make(map[string][]Entry)
	s.mu.Unlock()
}

func (s *Service) applySnapshot(snap Snapshot, setActive bool) {
	byName := make(map[string][]Entry, len(snap.Entries))
	uniquesByBase := make(map[string][]Entry)

	for _, entry := range snap.Entries {
		key := normalizeKey(entry.Name)
		if key == "" {
			continue
		}
		byName[key] = append(byName[key], entry)

		if entry.BaseType != "" && strings.HasPrefix(strings.ToLower(entry.Category), "unique") {
			baseKey := normalizeKey(entry.BaseType)
			uniquesByBase[baseKey] = append(uniquesByBase[baseKey], entry)
		}
	}

	snapLeague := strings.TrimSpace(snap.League)
	s.mu.Lock()
	defer s.mu.Unlock()
	if setActive || s.activeLeague == "" {
		s.activeLeague = snapLeague
	} else if !strings.EqualFold(s.activeLeague, snapLeague) {
		return
	}
	s.snapshot = snap
	s.byName = byName
	s.uniquesByBase = uniquesByBase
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
