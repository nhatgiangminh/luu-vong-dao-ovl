package trade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
)

const metadataFileName = "trade2_metadata.json"

// League describes a live Path of Exile 2 league returned by /api/trade2/data/leagues.
type League struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Realm string `json:"realm,omitempty"`
}

// StatEntry describes a Trade2 stat filter definition returned by /api/trade2/data/stats.
type StatEntry struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Type  string `json:"type"`
	Group string `json:"group,omitempty"`
}

// ItemEntry describes a Trade2 item/base-type row returned by /api/trade2/data/items.
type ItemEntry struct {
	Name     string `json:"name,omitempty"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Category string `json:"category,omitempty"`
	Unique   bool   `json:"unique,omitempty"`
}

// MetadataSnapshot is the locally cached bundle of Official Trade2 static metadata.
type MetadataSnapshot struct {
	UpdatedAt time.Time   `json:"updatedAt"`
	Leagues   []League    `json:"leagues"`
	Stats     []StatEntry `json:"stats"`
	Items     []ItemEntry `json:"items"`
}

// MetadataService synchronizes, caches, and indexes Official Trade2 static metadata
// (leagues, modifier stat IDs, and item base types) for O(1) in-memory lookup.
type MetadataService struct {
	dataDir   string
	transport Transport
	now       func() time.Time
	syncMu    sync.Mutex

	mu                      sync.RWMutex
	snapshot                MetadataSnapshot
	statsByTemplate         map[string][]StatEntry
	statsByUnsignedTemplate map[string][]StatEntry
	statsByID               map[string]StatEntry
	itemsByBase             map[string]ItemEntry
	baseTypesByLen          []string // non-unique base types sorted longest-first for Magic title matching
}

// Matches numeric roll values inside modifier lines so concrete rolls become Trade2 "#" templates.
var (
	signedNumberRe  = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
	multiSpaceRe    = regexp.MustCompile(`\s+`)
	reducedWordRe   = regexp.MustCompile(`(?i)\breduced\b`)
	increasedWordRe = regexp.MustCompile(`(?i)\bincreased\b`)
	lessWordRe      = regexp.MustCompile(`(?i)\bless\b`)
	moreWordRe      = regexp.MustCompile(`(?i)\bmore\b`)
)

// NewMetadataService creates a Trade2 metadata store backed by dataDir and transport.
func NewMetadataService(dataDir string, transport Transport, now func() time.Time) *MetadataService {
	if now == nil {
		now = time.Now
	}
	return &MetadataService{
		dataDir:                 dataDir,
		transport:               transport,
		now:                     now,
		statsByTemplate:         make(map[string][]StatEntry),
		statsByUnsignedTemplate: make(map[string][]StatEntry),
		statsByID:               make(map[string]StatEntry),
		itemsByBase:             make(map[string]ItemEntry),
	}
}

// CachePath returns the JSON cache file path inside the application data directory.
func (s *MetadataService) CachePath() string {
	return filepath.Join(s.dataDir, metadataFileName)
}

// Transport returns the underlying Trade Session transport shared by Trade2 API clients.
func (s *MetadataService) Transport() Transport {
	return s.transport
}

// LoadCached hydrates previously synced Trade2 static metadata from disk into O(1) lookup maps.
// Missing cache files on first launch return nil with empty lookup tables.
func (s *MetadataService) LoadCached() error {
	data, err := os.ReadFile(s.CachePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read cached trade2 metadata: %w", err)
	}

	var snap MetadataSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("decode cached trade2 metadata: %w", err)
	}

	s.applySnapshot(snap)
	return nil
}

// Sync fetches /data/leagues, /data/stats, and /data/items through the Trade Session transport,
// persists them atomically as JSON, and swaps the in-memory lookup tables on success.
// If any endpoint fails or returns 401/403 (SessionRequired), existing cached metadata stays intact.
func (s *MetadataService) Sync(ctx context.Context) (MetadataSnapshot, error) {
	if s.transport == nil {
		return MetadataSnapshot{}, fmt.Errorf("trade transport is not configured")
	}

	// Serialize syncs so concurrent triggers cannot interleave temp file writes or hammer Trade2.
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	leagues, err := s.fetchLeagues(ctx)
	if err != nil {
		return MetadataSnapshot{}, fmt.Errorf("fetch trade2 leagues: %w", err)
	}
	stats, err := s.fetchStats(ctx)
	if err != nil {
		return MetadataSnapshot{}, fmt.Errorf("fetch trade2 stats: %w", err)
	}
	items, err := s.fetchItems(ctx)
	if err != nil {
		return MetadataSnapshot{}, fmt.Errorf("fetch trade2 items: %w", err)
	}

	snap := MetadataSnapshot{
		UpdatedAt: s.now().UTC(),
		Leagues:   leagues,
		Stats:     stats,
		Items:     items,
	}

	if err := s.persist(snap); err != nil {
		return MetadataSnapshot{}, err
	}
	s.applySnapshot(snap)
	return snap, nil
}

// Leagues returns a defensive copy of the synced active live PoE2 leagues.
func (s *MetadataService) Leagues() []League {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.snapshot.Leagues) == 0 {
		return nil
	}
	out := make([]League, len(s.snapshot.Leagues))
	copy(out, s.snapshot.Leagues)
	return out
}

// StatsCount returns the number of loaded Trade2 stat entries.
func (s *MetadataService) StatsCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.snapshot.Stats)
}

// ItemsCount returns the number of loaded Trade2 item/base-type entries.
func (s *MetadataService) ItemsCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.snapshot.Items)
}

// UpdatedAt returns the timestamp of the last successful metadata sync (zero if never synced).
func (s *MetadataService) UpdatedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot.UpdatedAt
}

// ResolveStatID maps a parsed PoE2 modifier line and kind (explicit, implicit, enchant,
// fractured, desecrated, socketed) to its Official Trade2 StatEntry in O(1) time.
func (s *MetadataService) ResolveStatID(kind item.ModKind, modText string) (StatEntry, bool) {
	return s.ResolveStatIDForSlot(kind, modText, item.GearGroupNone, "")
}

// ResolveStatIDForSlot maps a modifier line to its Official Trade2 StatEntry using equipment
// slot context so Armour/Weapon local rolls prefer "(Local)" stats and slot-scoped modifiers
// prefer their matching Trade2 contextual tag (e.g. "(Jewel)", "(Charm)", "(Flask)", "(Global)").
func (s *MetadataService) ResolveStatIDForSlot(kind item.ModKind, modText string, gearGroup item.GearGroup, itemClass string) (StatEntry, bool) {
	baseCandidates := buildTemplateCandidates(modText)
	if len(baseCandidates) == 0 {
		return StatEntry{}, false
	}
	candidates := expandContextualTemplates(baseCandidates, gearGroup, itemClass)

	preferredTypes := preferredStatTypesForKind(kind)
	bestRank := len(preferredTypes) + 1
	var (
		bestMatch StatEntry
		found     bool
	)

	consider := func(entries []StatEntry) bool {
		if len(entries) == 0 {
			return false
		}
		entry, rank := pickBestStatEntry(entries, preferredTypes)
		if !found || rank < bestRank {
			bestMatch = entry
			bestRank = rank
			found = true
		}
		// Rank 0 means an exact slot-kind match (e.g., explicit -> explicit, socketed -> augment).
		return bestRank == 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	// First pass: check exact normalized templates (preserving "+#" signs), trying slot-contextual
	// templates (e.g. "(local)") before global fallbacks.
	for _, tmpl := range candidates {
		if consider(s.statsByTemplate[tmpl]) {
			return bestMatch, true
		}
	}

	// Second pass: sign-insensitive fallback so negative rolls (e.g. "-10% to Fire Resistance")
	// or unsigned Trade2 templates still prefer the matching slot kind over unrelated groups.
	for _, tmpl := range candidates {
		if consider(s.statsByUnsignedTemplate[stripTemplateSign(tmpl)]) {
			return bestMatch, true
		}
	}
	return bestMatch, found
}

// LookupStatByID returns a cached Trade2 StatEntry by its exact Trade2 stat ID in O(1) time.
func (s *MetadataService) LookupStatByID(id string) (StatEntry, bool) {
	key := strings.TrimSpace(id)
	if key == "" {
		return StatEntry{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.statsByID[key]
	return entry, ok
}

// LookupBaseType resolves a PoE2 item base type from the cached /data/items index.
func (s *MetadataService) LookupBaseType(baseType string) (ItemEntry, bool) {
	key := normalizeLookupKey(baseType)
	if key == "" {
		return ItemEntry{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.itemsByBase[key]
	return entry, ok
}

// ResolveBaseTypeFromTitle extracts the canonical PoE2 base type from an affix-decorated
// Magic item title (e.g. "Sanguine Sapphire Ring of the Tempest" -> "Sapphire Ring",
// "Blistering Ring" -> "Ring") by matching the longest known non-unique base type on word boundaries.
func (s *MetadataService) ResolveBaseTypeFromTitle(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "", false
	}
	lowerTitle := strings.ToLower(trimmed)
	paddedTitle := " " + lowerTitle + " "

	s.mu.RLock()
	defer s.mu.RUnlock()

	if exact, ok := s.itemsByBase[lowerTitle]; ok && !exact.Unique {
		return exact.Type, true
	}
	for _, base := range s.baseTypesByLen {
		if strings.Contains(paddedTitle, " "+strings.ToLower(base)+" ") {
			return base, true
		}
	}
	return "", false
}

// fetchJSON executes a GET request through the Trade Session transport with a descriptive
// User-Agent and classifies HTTP 401/403 or HTML Cloudflare/login challenges as SessionRequired.
func (s *MetadataService) fetchJSON(ctx context.Context, path string, dst any) error {
	resp, err := s.transport.Do(ctx, Request{
		Method: http.MethodGet,
		Path:   path,
		Headers: map[string]string{
			"User-Agent": UserAgent,
			"Accept":     "application/json",
		},
	})
	if err != nil {
		return err
	}
	return decodeTradeJSON(resp, path, dst)
}

func (s *MetadataService) fetchLeagues(ctx context.Context) ([]League, error) {
	var raw struct {
		Result []League `json:"result"`
	}
	if err := s.fetchJSON(ctx, PathLeagues, &raw); err != nil {
		return nil, err
	}

	// Filter to PoE2 leagues (realm == "" or "poe2") and deduplicate by league ID.
	seen := make(map[string]struct{}, len(raw.Result))
	out := make([]League, 0, len(raw.Result))
	for _, lg := range raw.Result {
		id := strings.TrimSpace(lg.ID)
		if id == "" {
			continue
		}
		realm := strings.ToLower(strings.TrimSpace(lg.Realm))
		if realm != "" && realm != "poe2" {
			continue
		}
		if _, dup := seen[strings.ToLower(id)]; dup {
			continue
		}
		seen[strings.ToLower(id)] = struct{}{}

		text := strings.TrimSpace(lg.Text)
		if text == "" {
			text = id
		}
		out = append(out, League{
			ID:    id,
			Text:  text,
			Realm: realm,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no PoE2 leagues returned")
	}
	return out, nil
}

func (s *MetadataService) fetchStats(ctx context.Context) ([]StatEntry, error) {
	var raw struct {
		Result []struct {
			Label   string `json:"label"`
			Entries []struct {
				ID   string `json:"id"`
				Text string `json:"text"`
				Type string `json:"type"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := s.fetchJSON(ctx, PathStats, &raw); err != nil {
		return nil, err
	}

	out := make([]StatEntry, 0, 2048)
	for _, group := range raw.Result {
		groupLabel := strings.TrimSpace(group.Label)
		for _, entry := range group.Entries {
			id := strings.TrimSpace(entry.ID)
			text := strings.TrimSpace(entry.Text)
			if id == "" || text == "" {
				continue
			}
			typ := strings.ToLower(strings.TrimSpace(entry.Type))
			if typ == "" {
				typ = strings.ToLower(groupLabel)
			}
			out = append(out, StatEntry{
				ID:    id,
				Text:  text,
				Type:  typ,
				Group: groupLabel,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no stat entries returned")
	}
	return out, nil
}

func (s *MetadataService) fetchItems(ctx context.Context) ([]ItemEntry, error) {
	var raw struct {
		Result []struct {
			Label   string `json:"label"`
			Entries []struct {
				Name  string `json:"name"`
				Type  string `json:"type"`
				Text  string `json:"text"`
				Flags struct {
					Unique bool `json:"unique"`
				} `json:"flags"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := s.fetchJSON(ctx, PathItems, &raw); err != nil {
		return nil, err
	}

	out := make([]ItemEntry, 0, 1024)
	for _, cat := range raw.Result {
		category := strings.TrimSpace(cat.Label)
		for _, entry := range cat.Entries {
			itemType := strings.TrimSpace(entry.Type)
			text := strings.TrimSpace(entry.Text)
			if itemType == "" {
				itemType = text
			}
			if itemType == "" {
				continue
			}
			if text == "" {
				text = itemType
			}
			out = append(out, ItemEntry{
				Name:     strings.TrimSpace(entry.Name),
				Type:     itemType,
				Text:     text,
				Category: category,
				Unique:   entry.Flags.Unique,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no item entries returned")
	}
	return out, nil
}

// applySnapshot builds fresh in-memory lookup maps before acquiring the write lock
// so readers never observe partially populated tables.
func (s *MetadataService) applySnapshot(snap MetadataSnapshot) {
	statsByTemplate := make(map[string][]StatEntry, len(snap.Stats))
	statsByUnsignedTemplate := make(map[string][]StatEntry, len(snap.Stats))
	statsByID := make(map[string]StatEntry, len(snap.Stats))
	for _, st := range snap.Stats {
		if st.ID != "" {
			statsByID[st.ID] = st
		}
		key := normalizeStatTemplate(st.Text)
		if key == "" {
			continue
		}
		statsByTemplate[key] = append(statsByTemplate[key], st)
		unsigned := stripTemplateSign(key)
		statsByUnsignedTemplate[unsigned] = append(statsByUnsignedTemplate[unsigned], st)
	}

	itemsByBase := make(map[string]ItemEntry, len(snap.Items))
	for _, it := range snap.Items {
		key := normalizeLookupKey(it.Type)
		if key == "" {
			continue
		}
		// Prefer the non-unique base-type entry when both a base item and Uniques share a Type.
		if existing, exists := itemsByBase[key]; exists && !existing.Unique && it.Unique {
			continue
		}
		itemsByBase[key] = it
	}

	baseTypesByLen := make([]string, 0, len(itemsByBase))
	for _, it := range itemsByBase {
		if !it.Unique && it.Type != "" {
			baseTypesByLen = append(baseTypesByLen, it.Type)
		}
	}
	sort.Slice(baseTypesByLen, func(i, j int) bool {
		if len(baseTypesByLen[i]) != len(baseTypesByLen[j]) {
			return len(baseTypesByLen[i]) > len(baseTypesByLen[j])
		}
		return baseTypesByLen[i] < baseTypesByLen[j]
	})

	s.mu.Lock()
	s.snapshot = snap
	s.statsByTemplate = statsByTemplate
	s.statsByUnsignedTemplate = statsByUnsignedTemplate
	s.statsByID = statsByID
	s.itemsByBase = itemsByBase
	s.baseTypesByLen = baseTypesByLen
	s.mu.Unlock()
}

// persist writes snap atomically using a sibling temp file + rename so crashes never
// leave a half-written trade2_metadata.json file on disk.
func (s *MetadataService) persist(snap MetadataSnapshot) error {
	if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
		return fmt.Errorf("create trade2 metadata dir: %w", err)
	}
	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encode trade2 metadata: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(s.dataDir, "trade2-metadata-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp trade2 metadata: %w", err)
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
		return fmt.Errorf("write temp trade2 metadata: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp trade2 metadata: %w", err)
	}
	if err := os.Rename(tmpPath, s.CachePath()); err != nil {
		return fmt.Errorf("replace trade2 metadata file: %w", err)
	}
	cleanup = false
	return nil
}

// buildTemplateCandidates converts a concrete modifier line (e.g. "+40% to Lightning Resistance"
// or "Adds 24 to 42 Physical Damage") into ordered normalized lookup templates.
func buildTemplateCandidates(modText string) []string {
	cleaned := strings.TrimSpace(modText)
	if cleaned == "" {
		return nil
	}

	// Preserve leading "+" on positive rolls ("+40%" -> "+#%"), while turning unsigned/negative
	// numbers into plain "#" ("24 to 42" -> "# to #", "-10%" -> "#%").
	withPlus := signedNumberRe.ReplaceAllStringFunc(cleaned, func(tok string) string {
		if strings.HasPrefix(tok, "+") {
			return "+#"
		}
		return "#"
	})
	withoutPlus := signedNumberRe.ReplaceAllString(cleaned, "#")

	seen := make(map[string]struct{}, 6)
	candidates := make([]string, 0, 6)
	add := func(raw string) {
		key := normalizeStatTemplate(raw)
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		candidates = append(candidates, key)
	}

	add(withPlus)
	add(withoutPlus)

	// PoE2 Trade2 often indexes only positive phrasing ("#% increased ...") even when an item
	// rolls a negative modifier ("10% reduced ..."); add polarity swaps as secondary fallbacks.
	for _, base := range []string{withPlus, withoutPlus} {
		if reducedWordRe.MatchString(base) {
			add(reducedWordRe.ReplaceAllString(base, "increased"))
		}
		if lessWordRe.MatchString(base) {
			add(lessWordRe.ReplaceAllString(base, "more"))
		}
	}
	return candidates
}

func stripTemplateSign(tmpl string) string {
	return strings.ReplaceAll(strings.ReplaceAll(tmpl, "+#", "#"), "-#", "#")
}

func normalizeStatTemplate(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	collapsed := multiSpaceRe.ReplaceAllString(trimmed, " ")
	return strings.ToLower(collapsed)
}

func normalizeLookupKey(text string) string {
	return strings.ToLower(strings.TrimSpace(text))
}

func preferredStatTypesForKind(kind item.ModKind) []string {
	switch kind {
	case item.ModImplicit:
		return []string{"implicit", "explicit"}
	case item.ModEnchant:
		return []string{"enchant", "explicit"}
	case item.ModFractured:
		return []string{"fractured", "explicit"}
	case item.ModDesecrated:
		return []string{"desecrated", "explicit"}
	case item.ModSocketed:
		// Official Trade2 /data/stats tags Rune/Soul Core entries with type "augment" (IDs "rune.stat_*").
		return []string{"augment", "rune", "explicit"}
	default:
		return []string{"explicit", "desecrated", "implicit", "enchant", "fractured", "augment", "rune"}
	}
}

// expandContextualTemplates prepends Trade2 parenthetical scope variants (such as " (local)" or
// " (jewel)") ahead of global templates only when appropriate for the item's equipment slot.
func expandContextualTemplates(base []string, gearGroup item.GearGroup, itemClass string) []string {
	// Step 1: Derive GearGroup from ItemClass when callers only populate ItemClass (e.g. direct search inputs).
	if gearGroup == item.GearGroupNone && strings.TrimSpace(itemClass) != "" {
		gearGroup = item.ClassifyGearGroup(itemClass, "")
	}
	if gearGroup == item.GearGroupNone {
		return base
	}

	// Step 2: Prepend "(local)" candidates strictly for slot-valid local stats (Armour defences / Weapon attack mods).
	tags := slotContextTags(gearGroup, itemClass)
	out := make([]string, 0, len(base)*(1+len(tags)+1))
	for _, tmpl := range base {
		if shouldPreferLocalStat(stripTemplateSign(tmpl), gearGroup, itemClass) {
			out = append(out, tmpl+" (local)")
		}
	}

	// Step 3: Append slot-contextual Trade2 tags (e.g. "(jewel)", "(charm)", "(flask)", "(global)") before plain fallbacks.
	for _, tag := range tags {
		for _, tmpl := range base {
			out = append(out, tmpl+" "+tag)
		}
	}
	if len(out) == 0 {
		return base
	}
	out = append(out, base...)
	return out
}

func shouldPreferLocalStat(unsignedTmpl string, gearGroup item.GearGroup, itemClass string) bool {
	cls := strings.ToLower(strings.TrimSpace(itemClass))
	switch gearGroup {
	case item.GearGroupArmour:
		// Guard against Gloves/Helmets rolling global Attack Speed or Accuracy Rating.
		return unsignedTmpl == "# to armour" ||
			unsignedTmpl == "#% increased armour" ||
			unsignedTmpl == "# to evasion rating" ||
			unsignedTmpl == "#% increased evasion rating" ||
			unsignedTmpl == "# to maximum energy shield" ||
			unsignedTmpl == "#% increased energy shield" ||
			unsignedTmpl == "#% increased block chance"
	case item.GearGroupWeapon:
		// Quivers are offhand accessories whose attack speed / accuracy modifiers are global.
		if strings.Contains(cls, "quiver") {
			return false
		}
		return unsignedTmpl == "#% increased attack speed" ||
			unsignedTmpl == "# to accuracy rating" ||
			unsignedTmpl == "culling strike"
	default:
		return false
	}
}

func slotContextTags(gearGroup item.GearGroup, itemClass string) []string {
	cls := strings.ToLower(strings.TrimSpace(itemClass))
	switch gearGroup {
	case item.GearGroupArmour:
		return []string{"(armour)"}
	case item.GearGroupWeapon:
		if strings.Contains(cls, "quiver") {
			return nil
		}
		return []string{"(weapons)"}
	case item.GearGroupJewellery:
		return []string{"(jewellery)", "(global)"}
	case item.GearGroupJewel:
		return []string{"(jewel)"}
	case item.GearGroupCharm:
		return []string{"(charm)"}
	case item.GearGroupFlask:
		return []string{"(flask)"}
	case item.GearGroupPrecursorTablet:
		return []string{"(tablets)"}
	default:
		return nil
	}
}

// pickBestStatEntry selects the highest-priority stat entry for preferredTypes and returns
// its priority rank (0 = exact slot kind match, len(preferredTypes) = non-preferred fallback).
func pickBestStatEntry(entries []StatEntry, preferredTypes []string) (StatEntry, int) {
	for rank, wanted := range preferredTypes {
		for _, e := range entries {
			if strings.EqualFold(e.Type, wanted) {
				return e, rank
			}
		}
	}
	return entries[0], len(preferredTypes)
}
