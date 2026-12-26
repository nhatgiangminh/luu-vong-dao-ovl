package ocr

import (
	"image"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	minFuzzyLabelLen       = 5
	maxFuzzyRatio          = 0.18
	maxStackCount          = 999999
	minSingleTokenWindowLn = 6
)

// MatchResult describes a Ground Check OCR match against an eligible currency,
// league consumable, or Lineage Support Gem entry in the local Price Catalog.
type MatchResult struct {
	Found          bool
	Entry          catalog.Entry
	StackSize      int
	RawText        string
	MatchedKey     string
	Exact          bool
	Distance       int
	DiagnosticText string
}

type indexedEntry struct {
	key     string
	folded  string
	runeLen int
}

var (
	// Matches leading stack prefixes such as "3x Exalted Orb", "12× Chaos Orb", "3 x Exalted Orb",
	// "x4 Orb of Alchemy", or "12 Chaos Orb" (never matching bare numbers without item text).
	stackSuffixXRe = regexp.MustCompile(`^(\d[\d,]*)\s*[xX×]\s+(.+)$`)
	stackPrefixXRe = regexp.MustCompile(`^[xX×]\s*(\d[\d,]*)\s+(.+)$`)
	stackSpaceRe   = regexp.MustCompile(`^(\d[\d,]*)\s+([A-Za-z].+)$`)

	// Synthetic level-suffixed catalog names (e.g. "Uncut Skill Gem (Level 20)") never appear
	// verbatim on ground labels.
	gemLevelSuffixRe = regexp.MustCompile(`\s*\(level\s+\d+\)\s*$`)

	labelPunctReplacer = strings.NewReplacer("’", "'", "‘", "'", "`", "'", "–", " ", "—", " ", "-", " ")
	// Fold classic OCR look-alike groups (0/o, i/l/1/|, 5/s) for Pass 2, Pass 3, and Pass 4 matching.
	confusableReplacer = strings.NewReplacer("0", "o", "i", "l", "1", "l", "|", "l", "5", "s")
)

// IsGroundCheckEligible reports whether a Price Catalog entry belongs to the standardized
// subset targeted by Ground Check OCR (currencies, league consumables, and fixed-name Lineage
// Support Gems). Strictly excludes Gear, Uniques, Uncut Gems, and Precursor Tablets (whose
// unidentified Unique ground labels share identical text with white tablets) per ADR 0004.
func IsGroundCheckEligible(entry catalog.Entry) bool {
	if entry.ExaltedValue <= 0 || strings.TrimSpace(entry.Name) == "" {
		return false
	}
	// Step 1: Reject entries carrying a BaseType (Uniques, Precursor Tablets, and gear bases)
	// and synthetic level-suffixed names.
	if strings.TrimSpace(entry.BaseType) != "" {
		return false
	}
	nameLower := strings.ToLower(strings.TrimSpace(entry.Name))
	if gemLevelSuffixRe.MatchString(nameLower) {
		return false
	}

	// Step 2: Allow Lineage Support Gems and Forgemarks explicitly while excluding Uniques,
	// Precursor Tablets, Uncut Gems, Waystones, and equipment categories.
	cat := strings.ToLower(strings.TrimSpace(entry.Category))
	if cat == "lineagesupportgems" || cat == "forgemarks" {
		return true
	}
	if strings.HasPrefix(cat, "unique") {
		return false
	}
	excludedSubstrings := []string{
		"gear", "weapon", "armour", "armor", "accessory", "accessories",
		"flask", "jewel", "charm", "tablet", "waystone", "uncut",
	}
	for _, bad := range excludedSubstrings {
		if strings.Contains(cat, bad) {
			return false
		}
	}
	if cat == "gem" || cat == "gems" || strings.HasSuffix(cat, "gem") || strings.HasSuffix(cat, "gems") {
		return false
	}
	return true
}

// ParseStackAndLabel strips noisy outer punctuation and optional leading stack counts
// (e.g. "3x Exalted Orb" -> 3, "Exalted Orb"; "12 Chaos Orb" -> 12, "Chaos Orb").
func ParseStackAndLabel(raw string) (stack int, label string) {
	cleaned := cleanOuterNoise(raw)
	if cleaned == "" {
		return 1, ""
	}

	stack = 1
	label = cleaned

	if m := stackSuffixXRe.FindStringSubmatch(cleaned); len(m) == 3 {
		if n := parsePositiveStack(m[1]); n > 0 {
			stack = n
			label = strings.TrimSpace(m[2])
		}
	} else if m := stackPrefixXRe.FindStringSubmatch(cleaned); len(m) == 3 {
		if n := parsePositiveStack(m[1]); n > 0 {
			stack = n
			label = strings.TrimSpace(m[2])
		}
	} else if m := stackSpaceRe.FindStringSubmatch(cleaned); len(m) == 3 {
		if n := parsePositiveStack(m[1]); n > 0 {
			stack = n
			label = strings.TrimSpace(m[2])
		}
	}

	return stack, cleanOuterNoise(label)
}

// MatchCurrency matches plain OCR text lines strictly against eligible standardized entries in snap.
func MatchCurrency(lines []string, snap catalog.Snapshot) MatchResult {
	positioned := make([]RecognizedLine, 0, len(lines))
	for _, l := range lines {
		positioned = append(positioned, RecognizedLine{Text: l})
	}
	return MatchCurrencyPositioned(positioned, image.Rectangle{}, snap)
}

// MatchCurrencyPositioned ranks OCR lines by BoundingRect proximity to the cursor center
// (center of imgBounds), then matches against eligible entries in snap via:
//   - Pass 1: exact normalized match (with optional vertical border-glyph stripping)
//   - Pass 2: unambiguous OCR-confusable match (0/o, 1/i/l/|, 5/s)
//   - Pass 3: bounded Levenshtein fuzzy match (rejecting ambiguous ties)
//   - Pass 4: token-window substring match inside noisy multi-label/HUD lines
func MatchCurrencyPositioned(lines []RecognizedLine, imgBounds image.Rectangle, snap catalog.Snapshot) MatchResult {
	if len(lines) == 0 || len(snap.Entries) == 0 {
		return MatchResult{}
	}

	// Step 1: Index eligible entries (currencies, league drops, Lineage Support Gems).
	byKey := make(map[string]catalog.Entry, len(snap.Entries))
	byConfusable := make(map[string][]string, len(snap.Entries))
	indexed := make([]indexedEntry, 0, len(snap.Entries))

	for _, e := range snap.Entries {
		if !IsGroundCheckEligible(e) {
			continue
		}
		key := normalizeOCRLabel(e.Name)
		if key == "" {
			continue
		}
		if prev, exists := byKey[key]; !exists {
			byKey[key] = e
			folded := foldOCRConfusables(key)
			indexed = append(indexed, indexedEntry{
				key:     key,
				folded:  folded,
				runeLen: utf8.RuneCountInString(folded),
			})
			byConfusable[folded] = append(byConfusable[folded], key)
		} else if e.ExaltedValue > prev.ExaltedValue {
			byKey[key] = e
		}
	}
	if len(byKey) == 0 {
		return MatchResult{}
	}

	// Step 2: Build candidate strings ordered by cursor-center proximity while preserving
	// vertically adjacent reading-order pairs (for wrapped names & split-line stack counts).
	rawCandidates := buildPositionedCandidates(lines, imgBounds)
	if len(rawCandidates) == 0 {
		return MatchResult{}
	}

	// Step 3: Pass 1 — exact normalized match (checking both raw and border-stripped variants).
	for _, cand := range rawCandidates {
		for _, variant := range borderTrimVariants(cand) {
			stack, label := ParseStackAndLabel(variant)
			norm := normalizeOCRLabel(label)
			if norm == "" {
				continue
			}
			if entry, ok := byKey[norm]; ok {
				return MatchResult{
					Found:      true,
					Entry:      entry,
					StackSize:  stack,
					RawText:    cand,
					MatchedKey: norm,
					Exact:      true,
					Distance:   0,
				}
			}
		}
	}

	// Step 4: Pass 2 — unambiguous exact match after folding OCR confusables (0->o, 1/i/|->l, 5->s).
	for _, cand := range rawCandidates {
		for _, variant := range borderTrimVariants(cand) {
			stack, label := ParseStackAndLabel(variant)
			norm := normalizeOCRLabel(label)
			if norm == "" {
				continue
			}
			matches := byConfusable[foldOCRConfusables(norm)]
			if len(matches) == 1 {
				key := matches[0]
				return MatchResult{
					Found:      true,
					Entry:      byKey[key],
					StackSize:  stack,
					RawText:    cand,
					MatchedKey: key,
					Exact:      false,
					Distance:   levenshtein(norm, key),
				}
			}
		}
	}

	// Step 5: Pass 3 — strict bounded Levenshtein fuzzy match across candidates (Unicode rune lengths).
	var (
		bestKey   string
		bestCand  string
		bestStack int
		bestDist  = 1 << 30
		bestRatio = 1.0
		ambiguous = false
	)

	for _, cand := range rawCandidates {
		for _, variant := range borderTrimVariants(cand) {
			stack, label := ParseStackAndLabel(variant)
			norm := normalizeOCRLabel(label)
			foldedCand := foldOCRConfusables(norm)
			candRunes := utf8.RuneCountInString(foldedCand)
			if candRunes < minFuzzyLabelLen {
				continue
			}

			for _, item := range indexed {
				maxDist := maxFuzzyDistance(item.runeLen)
				if maxDist == 0 {
					continue
				}
				lenDiff := candRunes - item.runeLen
				if lenDiff < 0 {
					lenDiff = -lenDiff
				}
				if lenDiff > maxDist {
					continue
				}

				dist := levenshtein(foldedCand, item.folded)
				if dist > maxDist {
					continue
				}
				maxLen := item.runeLen
				if candRunes > maxLen {
					maxLen = candRunes
				}
				ratio := float64(dist) / float64(maxLen)
				if ratio > maxFuzzyRatio {
					continue
				}

				switch {
				case dist < bestDist || (dist == bestDist && ratio < bestRatio-1e-9):
					bestDist = dist
					bestRatio = ratio
					bestKey = item.key
					bestCand = cand
					bestStack = stack
					ambiguous = false
				case dist == bestDist && item.key != bestKey && ratio <= bestRatio+1e-9:
					ambiguous = true
				}
			}
		}
	}

	if bestKey != "" && !ambiguous {
		return MatchResult{
			Found:      true,
			Entry:      byKey[bestKey],
			StackSize:  bestStack,
			RawText:    bestCand,
			MatchedKey: bestKey,
			Exact:      false,
			Distance:   bestDist,
		}
	}

	// Step 6: Pass 4 — contiguous token-window substring match for noisy lines where an adjacent
	// HUD element or neighboring loot label merged onto the same OCR line (longest window wins).
	for _, cand := range rawCandidates {
		if res := matchTokenWindow(cand, byKey, byConfusable); res.Found {
			return res
		}
	}

	return MatchResult{}
}

// orderLinesByCenter returns non-empty RecognizedLines ordered by proximity to the capture center
// (weighting vertical distance 2x because PoE2 ground labels stack vertically). When BoundingRect
// data is unavailable, original top-to-bottom order is preserved.
func orderLinesByCenter(lines []RecognizedLine, imgBounds image.Rectangle) []RecognizedLine {
	type rankedLine struct {
		line    RecognizedLine
		origIdx int
		distSq  float64
	}

	ranked := make([]rankedLine, 0, len(lines))
	hasAnyBox := !imgBounds.Empty()
	cx := float64(imgBounds.Min.X) + float64(imgBounds.Dx())/2.0
	cy := float64(imgBounds.Min.Y) + float64(imgBounds.Dy())/2.0

	anyBoxFound := false
	for i, l := range lines {
		txt := strings.TrimSpace(l.Text)
		if txt == "" {
			continue
		}
		l.Text = txt
		d := float64(i)
		if hasAnyBox && l.HasBox {
			anyBoxFound = true
			d = centerDistanceSq(l, cx, cy)
		}
		ranked = append(ranked, rankedLine{line: l, origIdx: i, distSq: d})
	}
	if anyBoxFound {
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].line.HasBox != ranked[j].line.HasBox {
				return ranked[i].line.HasBox
			}
			return ranked[i].distSq < ranked[j].distSq
		})
	}

	out := make([]RecognizedLine, len(ranked))
	for i, r := range ranked {
		out[i] = r.line
	}
	return out
}

func buildPositionedCandidates(lines []RecognizedLine, imgBounds image.Rectangle) []string {
	cleaned := make([]RecognizedLine, 0, len(lines))
	anyBox := false
	for _, l := range lines {
		if t := strings.TrimSpace(l.Text); t != "" {
			l.Text = t
			if l.HasBox {
				anyBox = true
			}
			cleaned = append(cleaned, l)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}

	// Fallback when no bounding boxes exist: preserve original reading-order pairs before singles.
	if !anyBox || imgBounds.Empty() {
		out := make([]string, 0, len(cleaned)*2)
		for i := 0; i+1 < len(cleaned); i++ {
			out = append(out, cleaned[i].Text+" "+cleaned[i+1].Text)
		}
		for _, l := range cleaned {
			out = append(out, l.Text)
		}
		return out
	}

	// Rank indices by proximity to capture center while allowing vertically close reading-order
	// neighbors (wrapped multi-line names / split stack prefixes) to pair before standalone lines.
	cx := float64(imgBounds.Min.X) + float64(imgBounds.Dx())/2.0
	cy := float64(imgBounds.Min.Y) + float64(imgBounds.Dy())/2.0
	order := make([]int, len(cleaned))
	dists := make([]float64, len(cleaned))
	for i, l := range cleaned {
		order[i] = i
		if l.HasBox {
			dists[i] = centerDistanceSq(l, cx, cy)
		} else {
			dists[i] = math.MaxFloat64
		}
	}
	sort.SliceStable(order, func(a, b int) bool {
		return dists[order[a]] < dists[order[b]]
	})

	seen := make(map[string]struct{}, len(cleaned)*3)
	out := make([]string, 0, len(cleaned)*3)
	add := func(s string) {
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}

	for _, idx := range order {
		cur := cleaned[idx]
		// Pair with an immediately preceding or following reading-order line only if vertically adjacent
		// (same wrapped label / split stack prefix), never merging distant stacked drop labels.
		if idx > 0 && areVerticallyAdjacent(cleaned[idx-1], cur) {
			add(cleaned[idx-1].Text + " " + cur.Text)
		}
		if idx+1 < len(cleaned) && areVerticallyAdjacent(cur, cleaned[idx+1]) {
			add(cur.Text + " " + cleaned[idx+1].Text)
		}
		add(cur.Text)
	}
	return out
}

func centerDistanceSq(l RecognizedLine, cx, cy float64) float64 {
	dx := (l.X + l.Width/2.0) - cx
	dy := ((l.Y + l.Height/2.0) - cy) * 2.0
	return dx*dx + dy*dy
}

func areVerticallyAdjacent(upper, lower RecognizedLine) bool {
	if !upper.HasBox || !lower.HasBox {
		return true
	}
	maxH := upper.Height
	if lower.Height > maxH {
		maxH = lower.Height
	}
	if maxH <= 0 {
		return true
	}
	gap := lower.Y - (upper.Y + upper.Height)
	return gap >= -maxH*0.5 && gap <= maxH*1.2
}

// borderTrimVariants returns cand plus an optional variant with stray single-character vertical
// loot-filter border glyphs (I, l, 1, |) stripped from the outer edges.
func borderTrimVariants(cand string) []string {
	trimmed := trimVerticalBorderTokens(cand)
	if trimmed == "" || trimmed == cand {
		return []string{cand}
	}
	return []string{cand, trimmed}
}

func trimVerticalBorderTokens(raw string) string {
	fields := strings.Fields(cleanOuterNoise(raw))
	if len(fields) < 2 {
		return raw
	}
	// Strip leading non-digit vertical border tokens ("I", "l", "|") and trailing ("I", "l", "1", "|").
	// Leading "1" is preserved because "1 Exalted Orb" is a valid stack count handled by ParseStackAndLabel.
	start := 0
	for start < len(fields)-1 && isLeadingBorderToken(fields[start]) {
		start++
	}
	end := len(fields)
	for end > start+1 && isTrailingBorderToken(fields[end-1]) {
		end--
	}
	return strings.Join(fields[start:end], " ")
}

func isLeadingBorderToken(tok string) bool {
	return tok == "I" || tok == "l" || tok == "|" || tok == "[" || tok == "]"
}

func isTrailingBorderToken(tok string) bool {
	return tok == "I" || tok == "l" || tok == "1" || tok == "|" || tok == "[" || tok == "]"
}

func matchTokenWindow(raw string, byKey map[string]catalog.Entry, byConfusable map[string][]string) MatchResult {
	fields := strings.Fields(cleanOuterNoise(raw))
	if len(fields) < 2 {
		return MatchResult{}
	}

	// Scan contiguous token windows from longest to shortest so multi-word item names
	// (e.g. "Greater Essence of Haste") always beat shorter substrings.
	for winLen := len(fields); winLen >= 1; winLen-- {
		for start := 0; start+winLen <= len(fields); start++ {
			if winLen == len(fields) {
				// Full-line candidates were already checked in Passes 1-3.
				continue
			}
			windowRaw := strings.Join(fields[start:start+winLen], " ")
			norm := normalizeOCRLabel(windowRaw)
			if norm == "" {
				continue
			}
			if winLen == 1 && utf8.RuneCountInString(norm) < minSingleTokenWindowLn {
				continue
			}

			var (
				matchedKey string
				exact      bool
			)
			if _, ok := byKey[norm]; ok {
				matchedKey = norm
				exact = true
			} else if matches := byConfusable[foldOCRConfusables(norm)]; len(matches) == 1 {
				matchedKey = matches[0]
			}
			if matchedKey == "" {
				continue
			}

			// Recover an immediately preceding stack token (e.g. "GOLD 3x EXALTED ORB" -> stack 3).
			stack := 1
			if start > 0 {
				if parsedStack, _ := ParseStackAndLabel(fields[start-1] + " " + windowRaw); parsedStack > 1 {
					stack = parsedStack
				}
			}

			return MatchResult{
				Found:      true,
				Entry:      byKey[matchedKey],
				StackSize:  stack,
				RawText:    raw,
				MatchedKey: matchedKey,
				Exact:      exact,
				Distance:   levenshtein(norm, matchedKey),
			}
		}
	}
	return MatchResult{}
}

func cleanOuterNoise(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func parsePositiveStack(raw string) int {
	digits := strings.ReplaceAll(raw, ",", "")
	n, err := strconv.Atoi(digits)
	if err != nil || n <= 0 {
		return 0
	}
	if n > maxStackCount {
		return maxStackCount
	}
	return n
}

func normalizeOCRLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	// Normalize curly apostrophes/dashes and keep letters, digits, apostrophes, interior '|',
	// and single spaces so foldOCRConfusables can fold '|' -> 'l' in Pass 2-4.
	s = labelPunctReplacer.Replace(s)

	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '|':
			b.WriteRune(r)
			lastSpace = false
		case unicode.IsSpace(r):
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func foldOCRConfusables(s string) string {
	return confusableReplacer.Replace(s)
}

func maxFuzzyDistance(runeLen int) int {
	switch {
	case runeLen < minFuzzyLabelLen:
		return 0
	case runeLen <= 8:
		return 1
	case runeLen <= 15:
		return 2
	default:
		return 3
	}
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			best := del
			if ins < best {
				best = ins
			}
			if sub < best {
				best = sub
			}
			curr[j] = best
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
