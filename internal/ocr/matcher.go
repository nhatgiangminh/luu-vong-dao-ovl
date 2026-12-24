package ocr

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	minFuzzyLabelLen = 5
	maxFuzzyRatio    = 0.18
	maxStackCount    = 999999
)

// MatchResult describes a Ground Check OCR match against an eligible currency or
// league consumable entry in the local Price Catalog.
type MatchResult struct {
	Found      bool
	Entry      catalog.Entry
	StackSize  int
	RawText    string
	MatchedKey string
	Exact      bool
	Distance   int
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

	labelPunctReplacer = strings.NewReplacer("’", "'", "‘", "'", "`", "'", "–", " ", "—", " ", "-", " ")
	// Fold classic OCR look-alike groups (0/o, i/l/1/|, 5/s) for Pass 2 & Pass 3 matching.
	confusableReplacer = strings.NewReplacer("0", "o", "i", "l", "1", "l", "|", "l", "5", "s")
)

// IsGroundCheckEligible reports whether a Price Catalog entry belongs to the standardized
// currency / league consumable subset targeted by Ground Check OCR.
// Strictly excludes Gear, Uniques (identified by BaseType or "Unique*" category), and Gems
// so Ground Check stays 100% independent of custom loot filter colors.
func IsGroundCheckEligible(entry catalog.Entry) bool {
	if entry.ExaltedValue <= 0 || strings.TrimSpace(entry.Name) == "" {
		return false
	}
	// Uniques and gear bases carry a BaseType in our normalized catalog.
	if strings.TrimSpace(entry.BaseType) != "" {
		return false
	}

	cat := strings.ToLower(strings.TrimSpace(entry.Category))
	if strings.HasPrefix(cat, "unique") {
		return false
	}
	excludedSubstrings := []string{
		"gear", "weapon", "armour", "armor", "accessory", "accessories",
		"flask", "jewel", "charm", "gem",
	}
	for _, bad := range excludedSubstrings {
		if strings.Contains(cat, bad) {
			return false
		}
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

// MatchCurrency matches OCR text lines strictly against eligible currency & league consumable
// entries in snap. Exact matches win first, followed by OCR-confusable exact matches, and
// finally bounded Levenshtein fuzzy matching (rejecting ambiguous ties).
func MatchCurrency(lines []string, snap catalog.Snapshot) MatchResult {
	if len(lines) == 0 || len(snap.Entries) == 0 {
		return MatchResult{}
	}

	// Step 1: Index eligible currency & league consumable entries (excluding Gear/Uniques/Gems).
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

	// Step 2: Build candidate strings with adjacent pairs first so split-line stack counts
	// (e.g. ["3x", "EXALTED ORB"]) and wrapped names preserve their full stack & text before
	// falling back to individual lines.
	rawCandidates := buildCandidateStrings(lines)

	// Step 3: Pass 1 — exact normalized match.
	for _, cand := range rawCandidates {
		stack, label := ParseStackAndLabel(cand)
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

	// Step 4: Pass 2 — exact match after folding common OCR confusables (0->o, 1/|->l, 5->s),
	// accepted only when unambiguous (exactly 1 catalog item shares the folded key).
	for _, cand := range rawCandidates {
		stack, label := ParseStackAndLabel(cand)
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

	// Step 5: Pass 3 — strict bounded Levenshtein fuzzy match across all candidates using
	// Unicode rune counts consistently so non-ASCII OCR noise cannot skew length/ratio gates.
	var (
		bestKey   string
		bestCand  string
		bestStack int
		bestDist  = 1 << 30
		bestRatio = 1.0
		ambiguous = false
	)

	for _, cand := range rawCandidates {
		stack, label := ParseStackAndLabel(cand)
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

	return MatchResult{}
}

func buildCandidateStrings(lines []string) []string {
	cleaned := make([]string, 0, len(lines))
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}

	// Emit adjacent joined pairs before standalone lines so split stack prefixes
	// (e.g. ["3x", "EXALTED ORB"]) match with StackSize=3 instead of falling back to 1.
	out := make([]string, 0, len(cleaned)*2)
	for i := 0; i+1 < len(cleaned); i++ {
		out = append(out, cleaned[i]+" "+cleaned[i+1])
	}
	out = append(out, cleaned...)
	return out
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
	// and single spaces so foldOCRConfusables can fold '|' -> 'l' in Pass 2 & Pass 3.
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
