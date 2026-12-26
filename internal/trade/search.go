package trade

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
)

const (
	// Official Trade2 /fetch endpoint caps each request at 10 item IDs.
	maxFetchBatchSize = 10

	// Fetch at most 2 batches (20 listings) so outlier trimming and 25th-75th percentiles
	// have a solid sample without burning Trade2 rate-limit budget.
	maxFetchTotalIDs = 20

	// StatusSecurable targets Instant Buyout / Merchant Tab listings first in PoE2 Trade2.
	StatusSecurable = "securable"

	// StatusAvailable falls back to Instant Buyout + Online In-Person listings when no
	// Instant Buyout listings exist for a niche rare item.
	StatusAvailable = "available"
)

// BoundFilter holds optional lower/upper numeric search bounds after Mod Roll Tolerance.
type BoundFilter struct {
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

// StatFilterInput represents a single user-checked modifier row from Gear Check Panel.
type StatFilterInput struct {
	StatID string       `json:"statId,omitempty"`
	Kind   item.ModKind `json:"kind,omitempty"`
	Text   string       `json:"text,omitempty"`
	Min    *float64     `json:"min,omitempty"`
	Max    *float64     `json:"max,omitempty"`
}

// GearSearchInput captures all checked modifiers, Normalized Gear Stats, and metadata filters
// submitted when the player clicks Search or presses Enter in Gear Check Panel.
type GearSearchInput struct {
	League        string            `json:"league,omitempty"`
	BaseType      string            `json:"baseType,omitempty"`
	MatchBaseType bool              `json:"matchBaseType,omitempty"`
	ItemClass     string            `json:"itemClass,omitempty"`
	GearGroup     string            `json:"gearGroup,omitempty"`
	Rarity        string            `json:"rarity,omitempty"`
	ItemLevel     *int              `json:"itemLevel,omitempty"`
	Sockets       *int              `json:"sockets,omitempty"`
	Corrupted     string            `json:"corrupted,omitempty"` // "no", "yes", "any"
	TotalDPS      *BoundFilter      `json:"totalDPS,omitempty"`
	PhysicalDPS   *BoundFilter      `json:"physicalDPS,omitempty"`
	ElementalDPS  *BoundFilter      `json:"elementalDPS,omitempty"`
	Armour        *BoundFilter      `json:"armour,omitempty"`
	Evasion       *BoundFilter      `json:"evasion,omitempty"`
	EnergyShield  *BoundFilter      `json:"energyShield,omitempty"`
	Stats         []StatFilterInput `json:"stats,omitempty"`
}

// SearchPayload is the JSON request body sent to POST /api/trade2/search/poe2/{league}.
type SearchPayload struct {
	Query SearchQuery       `json:"query"`
	Sort  map[string]string `json:"sort"`
}

type SearchQuery struct {
	Status  OptionFilter  `json:"status"`
	Type    string        `json:"type,omitempty"`
	Stats   []StatGroup   `json:"stats"`
	Filters SearchFilters `json:"filters,omitempty"`
}

type OptionFilter struct {
	Option string `json:"option"`
}

type StatGroup struct {
	Type    string           `json:"type"`
	Filters []StatQueryEntry `json:"filters"`
}

type StatQueryEntry struct {
	ID    string       `json:"id"`
	Value *BoundFilter `json:"value,omitempty"`
}

type SearchFilters struct {
	TypeFilters      *FilterSection[TypeFiltersBody]      `json:"type_filters,omitempty"`
	EquipmentFilters *FilterSection[EquipmentFiltersBody] `json:"equipment_filters,omitempty"`
	MiscFilters      *FilterSection[MiscFiltersBody]      `json:"misc_filters,omitempty"`
	TradeFilters     *FilterSection[TradeFiltersBody]     `json:"trade_filters,omitempty"`
}

type FilterSection[T any] struct {
	Filters T `json:"filters"`
}

type TypeFiltersBody struct {
	Category *OptionFilter `json:"category,omitempty"`
	Rarity   *OptionFilter `json:"rarity,omitempty"`
}

type EquipmentFiltersBody struct {
	DPS         *BoundFilter `json:"dps,omitempty"`
	PDPS        *BoundFilter `json:"pdps,omitempty"`
	EDPS        *BoundFilter `json:"edps,omitempty"`
	Armour      *BoundFilter `json:"ar,omitempty"`
	Evasion     *BoundFilter `json:"ev,omitempty"`
	EnergyShield *BoundFilter `json:"es,omitempty"`
	RuneSockets *BoundFilter `json:"rune_sockets,omitempty"`
}

type MiscFiltersBody struct {
	ItemLevel *BoundFilter  `json:"ilvl,omitempty"`
	Corrupted *OptionFilter `json:"corrupted,omitempty"`
}

type TradeFiltersBody struct {
	SaleType *OptionFilter `json:"sale_type,omitempty"`
}

// RawListing represents a single parsed listing fetched from GET /api/trade2/fetch/{ids}.
type RawListing struct {
	ID            string
	IndexedAt     time.Time
	Account       string
	Amount        float64
	Currency      string
	InstantBuyout bool
	ItemName      string
	ItemLevel     int
	Corrupted     bool
}

// SearchResult holds the live Official Trade2 search metadata and fetched listings.
type SearchResult struct {
	SearchID          string
	SearchURL         string
	League            string
	TotalMatches      int
	InstantBuyoutOnly bool
	Listings          []RawListing
	SkippedMods       []string
}

// SearchClient executes Official PoE2 Trade2 /search and batched /fetch requests
// through the Trade Session transport.
type SearchClient struct {
	transport Transport
	meta      *MetadataService
}

// NewSearchClient creates a SearchClient backed by transport and optional cached Trade2 metadata.
func NewSearchClient(transport Transport, meta *MetadataService) *SearchClient {
	return &SearchClient{
		transport: transport,
		meta:      meta,
	}
}

// BuildSearchPayload maps checked modifiers, Normalized Gear Stats, and metadata filters
// onto an Official PoE2 Trade2 search JSON payload. Returns any checked modifier lines
// that could not be mapped to a Trade2 stat ID in skippedMods.
func BuildSearchPayload(input GearSearchInput, meta *MetadataService, statusOption string) (SearchPayload, []string, error) {
	if statusOption == "" {
		statusOption = StatusSecurable
	}

	// Step 1: Validate and convert checked modifiers into Trade2 stat filter entries.
	gearGroup := item.GearGroup(strings.TrimSpace(input.GearGroup))
	if gearGroup == item.GearGroupNone {
		gearGroup = item.ClassifyGearGroup(input.ItemClass, input.BaseType)
	}
	statFilters := make([]StatQueryEntry, 0, len(input.Stats))
	var skippedMods []string
	for _, st := range input.Stats {
		if err := validateBoundFilter(st.Min, st.Max, st.Text); err != nil {
			return SearchPayload{}, nil, err
		}

		statID := strings.TrimSpace(st.StatID)
		statTemplate := ""
		if statID != "" && meta != nil {
			if existing, ok := meta.LookupStatByID(statID); ok {
				statTemplate = existing.Text
			}
		} else if statID == "" && meta != nil && strings.TrimSpace(st.Text) != "" {
			if resolved, ok := meta.ResolveStatIDForSlot(st.Kind, st.Text, gearGroup, input.ItemClass); ok {
				statID = resolved.ID
				statTemplate = resolved.Text
			}
		}
		if statID == "" {
			if label := strings.TrimSpace(st.Text); label != "" {
				skippedMods = append(skippedMods, label)
			}
			continue
		}

		entry := StatQueryEntry{ID: statID}
		if st.Min != nil || st.Max != nil {
			bound := cloneBound(&BoundFilter{Min: st.Min, Max: st.Max})
			// When a negative-worded mod ("12% reduced ...") maps onto an inverted positive Trade2
			// stat ("#% increased ..."), negate and swap min/max (min: 10 -> max: -10).
			if needsPolarityNegation(st.Text, statTemplate) {
				bound = negateBoundFilter(bound)
			}
			entry.Value = bound
		}
		statFilters = append(statFilters, entry)
	}

	// Step 2: Validate and populate unified PoE2 equipment_filters (weapon DPS, armour defences, rune sockets).
	equip, hasEquip, err := buildEquipmentFilters(input)
	if err != nil {
		return SearchPayload{}, nil, err
	}

	// Step 3: Populate type_filters (category + nonunique rarity so Rare/Magic searches stay clean).
	categoryOpt := tradeCategoryForItemClass(input.ItemClass)
	typeBody := TypeFiltersBody{
		Rarity: &OptionFilter{Option: "nonunique"},
	}
	if categoryOpt != "" {
		typeBody.Category = &OptionFilter{Option: categoryOpt}
	}

	// Only lock exact BaseType when explicitly requested or when item class has no known Trade2 category.
	// Magic items carry affix-decorated titles (e.g. "Sanguine Sapphire Ring of the Tempest"), so
	// extract the canonical base type from cached /data/items metadata or omit query.type to avoid HTTP 400.
	baseType := ""
	if trimmedBase := strings.TrimSpace(input.BaseType); trimmedBase != "" && (input.MatchBaseType || categoryOpt == "") {
		if strings.EqualFold(strings.TrimSpace(input.Rarity), "Magic") {
			if meta != nil {
				if canonical, ok := meta.ResolveBaseTypeFromTitle(trimmedBase); ok {
					baseType = canonical
				}
			}
		} else {
			baseType = trimmedBase
		}
	}

	// Step 4: Populate misc_filters (item level and corrupted status).
	var miscBody MiscFiltersBody
	hasMisc := false
	if input.ItemLevel != nil && *input.ItemLevel > 0 {
		minLvl := float64(*input.ItemLevel)
		miscBody.ItemLevel = &BoundFilter{Min: &minLvl}
		hasMisc = true
	}
	switch strings.ToLower(strings.TrimSpace(input.Corrupted)) {
	case "no", "false":
		miscBody.Corrupted = &OptionFilter{Option: "false"}
		hasMisc = true
	case "yes", "true":
		miscBody.Corrupted = &OptionFilter{Option: "true"}
		hasMisc = true
	}

	// Reject queries where every checked modifier failed to resolve and no equipment stat narrowed
	// the search (do not let default Corrupted:"no" silently run an unfiltered floor-price query).
	if len(input.Stats) > 0 && len(statFilters) == 0 && !hasEquip {
		return SearchPayload{}, skippedMods, fmt.Errorf("checked modifiers could not be resolved to Trade2 stat IDs — sync Trade2 metadata first")
	}

	filters := SearchFilters{
		TypeFilters: &FilterSection[TypeFiltersBody]{Filters: typeBody},
		TradeFilters: &FilterSection[TradeFiltersBody]{
			Filters: TradeFiltersBody{
				SaleType: &OptionFilter{Option: "priced"},
			},
		},
	}
	if hasEquip {
		filters.EquipmentFilters = &FilterSection[EquipmentFiltersBody]{Filters: equip}
	}
	if hasMisc {
		filters.MiscFilters = &FilterSection[MiscFiltersBody]{Filters: miscBody}
	}

	return SearchPayload{
		Query: SearchQuery{
			Status:  OptionFilter{Option: statusOption},
			Type:    baseType,
			Stats:   []StatGroup{{Type: "and", Filters: statFilters}},
			Filters: filters,
		},
		Sort: map[string]string{"price": "asc"},
	}, skippedMods, nil
}

// Search executes POST /api/trade2/search/poe2/{league} prioritizing Instant Buyout / Merchant Tab
// listings ("securable"), automatically falling back to "available" if zero buyout listings match,
// and fetches up to 20 listing details in batches of at most 10 IDs.
func (c *SearchClient) Search(ctx context.Context, league string, input GearSearchInput) (SearchResult, error) {
	if c.transport == nil {
		return SearchResult{}, fmt.Errorf("trade transport is not configured")
	}
	lg := strings.TrimSpace(league)
	if lg == "" {
		lg = strings.TrimSpace(input.League)
	}
	if lg == "" {
		return SearchResult{}, fmt.Errorf("active league is required for Gear Check search")
	}

	// Step 1: Query Official Trade2 prioritizing Instant Buyout / Merchant Tab listings first.
	payload, skippedMods, err := BuildSearchPayload(input, c.meta, StatusSecurable)
	if err != nil {
		return SearchResult{}, err
	}

	instantOnly := true
	searchResp, err := c.postSearch(ctx, lg, payload)
	if err != nil {
		return SearchResult{}, err
	}

	// Step 2: If no Instant Buyout listings match, fall back once to Instant Buyout + Online In-Person.
	if len(searchResp.Result) == 0 {
		fallbackPayload := payload
		fallbackPayload.Query.Status = OptionFilter{Option: StatusAvailable}
		fallbackResp, fallbackErr := c.postSearch(ctx, lg, fallbackPayload)
		if fallbackErr != nil {
			return SearchResult{}, fallbackErr
		}
		searchResp = fallbackResp
		instantOnly = false
	}

	res := SearchResult{
		SearchID:          searchResp.ID,
		SearchURL:         TradeWebSearchURL(lg, searchResp.ID),
		League:            lg,
		TotalMatches:      searchResp.Total,
		InstantBuyoutOnly: instantOnly,
		SkippedMods:       skippedMods,
	}
	if len(searchResp.Result) == 0 {
		return res, nil
	}

	// Step 3: Fetch listing details in strict batches of <= 10 IDs (up to 20 total listings).
	ids := searchResp.Result
	if len(ids) > maxFetchTotalIDs {
		ids = ids[:maxFetchTotalIDs]
	}
	listings, err := c.fetchListingsBatched(ctx, searchResp.ID, ids, instantOnly)
	if err != nil {
		return SearchResult{}, err
	}
	res.Listings = listings
	return res, nil
}

type tradeSearchAPIResponse struct {
	ID     string   `json:"id"`
	Result []string `json:"result"`
	Total  int      `json:"total"`
}

func (c *SearchClient) postSearch(ctx context.Context, league string, payload SearchPayload) (tradeSearchAPIResponse, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return tradeSearchAPIResponse{}, fmt.Errorf("encode trade2 search payload: %w", err)
	}

	path := "/api/trade2/search/poe2/" + url.PathEscape(league)
	resp, err := c.transport.Do(ctx, Request{
		Method: http.MethodPost,
		Path:   path,
		Headers: map[string]string{
			"User-Agent":   UserAgent,
			"Accept":       "application/json",
			"Content-Type": "application/json",
		},
		Body: encoded,
	})
	if err != nil {
		return tradeSearchAPIResponse{}, fmt.Errorf("trade2 search request: %w", err)
	}

	var decoded tradeSearchAPIResponse
	if err := decodeTradeJSON(resp, path, &decoded); err != nil {
		return tradeSearchAPIResponse{}, err
	}
	if strings.TrimSpace(decoded.ID) == "" {
		return tradeSearchAPIResponse{}, fmt.Errorf("trade2 search returned empty query id")
	}
	return decoded, nil
}

func (c *SearchClient) fetchListingsBatched(ctx context.Context, searchID string, ids []string, forcedSecurable bool) ([]RawListing, error) {
	listings := make([]RawListing, 0, len(ids))

	for start := 0; start < len(ids); start += maxFetchBatchSize {
		end := start + maxFetchBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		batch, err := c.fetchBatch(ctx, searchID, ids[start:end], forcedSecurable)
		if err != nil {
			return nil, err
		}
		listings = append(listings, batch...)
	}
	return listings, nil
}

func (c *SearchClient) fetchBatch(ctx context.Context, searchID string, batchIDs []string, forcedSecurable bool) ([]RawListing, error) {
	escaped := make([]string, len(batchIDs))
	for i, id := range batchIDs {
		escaped[i] = url.PathEscape(id)
	}
	path := fmt.Sprintf("/api/trade2/fetch/%s?query=%s&realm=poe2", strings.Join(escaped, ","), url.QueryEscape(searchID))

	resp, err := c.transport.Do(ctx, Request{
		Method: http.MethodGet,
		Path:   path,
		Headers: map[string]string{
			"User-Agent": UserAgent,
			"Accept":     "application/json",
		},
	})
	if err != nil {
		return nil, fmt.Errorf("trade2 fetch request: %w", err)
	}

	var decoded struct {
		Result []struct {
			ID      string `json:"id"`
			Listing struct {
				Method  string `json:"method"`
				Indexed string `json:"indexed"`
				Fee     int    `json:"fee"`
				Account struct {
					Name string `json:"name"`
				} `json:"account"`
				Price *struct {
					Type     string  `json:"type"`
					Amount   float64 `json:"amount"`
					Currency string  `json:"currency"`
				} `json:"price"`
			} `json:"listing"`
			Item struct {
				Name      string `json:"name"`
				BaseType  string `json:"baseType"`
				ILvl      int    `json:"ilvl"`
				Corrupted bool   `json:"corrupted"`
			} `json:"item"`
		} `json:"result"`
	}
	if err := decodeTradeJSON(resp, path, &decoded); err != nil {
		return nil, err
	}

	out := make([]RawListing, 0, len(decoded.Result))
	for _, row := range decoded.Result {
		if row.Listing.Price == nil || row.Listing.Price.Amount <= 0 || strings.TrimSpace(row.Listing.Price.Currency) == "" {
			continue
		}
		indexedAt, _ := time.Parse(time.RFC3339, strings.TrimSpace(row.Listing.Indexed))
		method := strings.ToLower(strings.TrimSpace(row.Listing.Method))
		// Mark listings as Instant Buyout when queried under status=securable OR when Trade2
		// identifies them via merchant/securable method or gold buyout fee.
		isBuyout := forcedSecurable || method == "securable" || method == "merchant" || method == "buyout" || row.Listing.Fee > 0

		name := strings.TrimSpace(row.Item.Name)
		if name == "" {
			name = strings.TrimSpace(row.Item.BaseType)
		}
		out = append(out, RawListing{
			ID:            row.ID,
			IndexedAt:     indexedAt,
			Account:       strings.TrimSpace(row.Listing.Account.Name),
			Amount:        row.Listing.Price.Amount,
			Currency:      strings.ToLower(strings.TrimSpace(row.Listing.Price.Currency)),
			InstantBuyout: isBuyout,
			ItemName:      name,
			ItemLevel:     row.Item.ILvl,
			Corrupted:     row.Item.Corrupted,
		})
	}
	return out, nil
}

func buildEquipmentFilters(input GearSearchInput) (EquipmentFiltersBody, bool, error) {
	var body EquipmentFiltersBody
	hasAny := false

	assign := func(label string, src *BoundFilter, dst **BoundFilter) error {
		if src == nil || (src.Min == nil && src.Max == nil) {
			return nil
		}
		if err := validateBoundFilter(src.Min, src.Max, label); err != nil {
			return err
		}
		*dst = cloneBound(src)
		hasAny = true
		return nil
	}

	if err := assign("Total DPS", input.TotalDPS, &body.DPS); err != nil {
		return body, false, err
	}
	if err := assign("Physical DPS", input.PhysicalDPS, &body.PDPS); err != nil {
		return body, false, err
	}
	if err := assign("Elemental DPS", input.ElementalDPS, &body.EDPS); err != nil {
		return body, false, err
	}
	if err := assign("Armour", input.Armour, &body.Armour); err != nil {
		return body, false, err
	}
	if err := assign("Evasion", input.Evasion, &body.Evasion); err != nil {
		return body, false, err
	}
	if err := assign("Energy Shield", input.EnergyShield, &body.EnergyShield); err != nil {
		return body, false, err
	}
	if input.Sockets != nil && *input.Sockets > 0 {
		minSock := float64(*input.Sockets)
		body.RuneSockets = &BoundFilter{Min: &minSock}
		hasAny = true
	}
	return body, hasAny, nil
}

func validateBoundFilter(minVal, maxVal *float64, label string) error {
	if minVal != nil && (math.IsNaN(*minVal) || math.IsInf(*minVal, 0)) {
		return fmt.Errorf("invalid min bound for %s", label)
	}
	if maxVal != nil && (math.IsNaN(*maxVal) || math.IsInf(*maxVal, 0)) {
		return fmt.Errorf("invalid max bound for %s", label)
	}
	if minVal != nil && maxVal != nil && *minVal > *maxVal {
		return fmt.Errorf("min bound (%.2f) cannot exceed max bound (%.2f) for %s", *minVal, *maxVal, label)
	}
	return nil
}

func cloneBound(b *BoundFilter) *BoundFilter {
	if b == nil {
		return nil
	}
	cp := &BoundFilter{}
	if b.Min != nil {
		v := *b.Min
		cp.Min = &v
	}
	if b.Max != nil {
		v := *b.Max
		cp.Max = &v
	}
	return cp
}

func needsPolarityNegation(modText, statTemplate string) bool {
	if modText == "" || statTemplate == "" {
		return false
	}
	if reducedWordRe.MatchString(modText) && increasedWordRe.MatchString(statTemplate) {
		return true
	}
	return lessWordRe.MatchString(modText) && moreWordRe.MatchString(statTemplate)
}

func negateBoundFilter(b *BoundFilter) *BoundFilter {
	if b == nil {
		return nil
	}
	out := &BoundFilter{}
	if b.Min != nil {
		v := -(*b.Min)
		out.Max = &v
	}
	if b.Max != nil {
		v := -(*b.Max)
		out.Min = &v
	}
	return out
}

// tradeCategoryForItemClass maps English PoE2 Item Class headers to Official Trade2 category options.
func tradeCategoryForItemClass(itemClass string) string {
	switch strings.ToLower(strings.TrimSpace(itemClass)) {
	case "claws":
		return "weapon.claw"
	case "daggers":
		return "weapon.dagger"
	case "wands":
		return "weapon.wand"
	case "one hand swords":
		return "weapon.onesword"
	case "one hand axes":
		return "weapon.oneaxe"
	case "one hand maces":
		return "weapon.onemace"
	case "spears":
		return "weapon.spear"
	case "flails":
		return "weapon.flail"
	case "sceptres":
		return "weapon.sceptre"
	case "bows":
		return "weapon.bow"
	case "staves":
		return "weapon.staff"
	case "quarterstaves":
		return "weapon.warstaff"
	case "two hand swords":
		return "weapon.twosword"
	case "two hand axes":
		return "weapon.twoaxe"
	case "two hand maces":
		return "weapon.twomace"
	case "crossbows":
		return "weapon.crossbow"
	case "body armours":
		return "armour.chest"
	case "helmets":
		return "armour.helmet"
	case "gloves":
		return "armour.gloves"
	case "boots":
		return "armour.boots"
	case "shields":
		return "armour.shield"
	case "bucklers":
		return "armour.buckler"
	case "foci", "focuses":
		return "armour.focus"
	case "quivers":
		return "armour.quiver"
	case "amulets":
		return "accessory.amulet"
	case "rings":
		return "accessory.ring"
	case "belts":
		return "accessory.belt"
	case "life flasks", "mana flasks", "utility flasks", "flasks":
		return "flask"
	case "charms":
		return "flask.charm"
	case "jewels":
		return "jewel"
	case "waystones":
		return "map.waystone"
	case "tablet", "tablets", "precursor tablets":
		return "map.tablet"
	default:
		return ""
	}
}
