package item

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// NormalizedStats holds PoE2 weapon DPS and armour defence values normalized to
// 20% Quality (for uncorrupted gear) with Socketed Mods (Runes / Soul Cores) excluded.
type NormalizedStats struct {
	HasWeaponStats bool    `json:"hasWeaponStats,omitempty"`
	PDPS           float64 `json:"pDPS,omitempty"`
	EDPS           float64 `json:"eDPS,omitempty"`
	TotalDPS       float64 `json:"totalDPS,omitempty"`

	HasArmourStats bool `json:"hasArmourStats,omitempty"`
	Armour         int  `json:"armour,omitempty"`
	Evasion        int  `json:"evasion,omitempty"`
	EnergyShield   int  `json:"energyShield,omitempty"`
}

type damageRange struct {
	min float64
	max float64
}

func (d damageRange) avg() float64 {
	return (d.min + d.max) / 2.0
}

type rawGearProperties struct {
	physDamage   damageRange
	elemDamages  []damageRange
	chaosDamage  damageRange
	attacksPerSec float64
	armour       float64
	evasion      float64
	energyShield float64
}

var (
	damagePairRe  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*-\s*(\d+(?:\.\d+)?)`)
	floatTokenRe  = regexp.MustCompile(`\d+(?:\.\d+)?`)
	incPctModRe   = regexp.MustCompile(`(?i)^\+?(\d+(?:\.\d+)?)%\s+increased\s+(.+)$`)
	flatAddsModRe = regexp.MustCompile(`(?i)^adds\s+(\d+(?:\.\d+)?)\s+to\s+(\d+(?:\.\d+)?)\s+(physical|fire|cold|lightning|chaos)\s+damage$`)
)

func parseRawStatLine(line string, out *rawGearProperties) {
	switch {
	case strings.HasPrefix(line, "Physical Damage:"):
		if pairs := parseDamagePairs(strings.TrimPrefix(line, "Physical Damage:")); len(pairs) > 0 {
			out.physDamage = pairs[0]
		}
	case strings.HasPrefix(line, "Elemental Damage:"):
		out.elemDamages = append(out.elemDamages, parseDamagePairs(strings.TrimPrefix(line, "Elemental Damage:"))...)
	case strings.HasPrefix(line, "Fire Damage:"):
		out.elemDamages = append(out.elemDamages, parseDamagePairs(strings.TrimPrefix(line, "Fire Damage:"))...)
	case strings.HasPrefix(line, "Cold Damage:"):
		out.elemDamages = append(out.elemDamages, parseDamagePairs(strings.TrimPrefix(line, "Cold Damage:"))...)
	case strings.HasPrefix(line, "Lightning Damage:"):
		out.elemDamages = append(out.elemDamages, parseDamagePairs(strings.TrimPrefix(line, "Lightning Damage:"))...)
	case strings.HasPrefix(line, "Chaos Damage:"):
		if pairs := parseDamagePairs(strings.TrimPrefix(line, "Chaos Damage:")); len(pairs) > 0 {
			out.chaosDamage = pairs[0]
		}
	case strings.HasPrefix(line, "Attacks per Second:"):
		out.attacksPerSec = parseFirstFloat(strings.TrimPrefix(line, "Attacks per Second:"))
	case strings.HasPrefix(line, "Armour:"):
		out.armour = parseFirstFloat(strings.TrimPrefix(line, "Armour:"))
	case strings.HasPrefix(line, "Evasion Rating:"):
		out.evasion = parseFirstFloat(strings.TrimPrefix(line, "Evasion Rating:"))
	case strings.HasPrefix(line, "Energy Shield:"):
		out.energyShield = parseFirstFloat(strings.TrimPrefix(line, "Energy Shield:"))
	}
}

func parseDamagePairs(raw string) []damageRange {
	matches := damagePairRe.FindAllStringSubmatch(raw, -1)
	out := make([]damageRange, 0, len(matches))
	for _, m := range matches {
		lo, err1 := strconv.ParseFloat(m[1], 64)
		hi, err2 := strconv.ParseFloat(m[2], 64)
		if err1 == nil && err2 == nil {
			out = append(out, damageRange{min: lo, max: hi})
		}
	}
	return out
}

func parseFirstFloat(raw string) float64 {
	tok := floatTokenRe.FindString(raw)
	if tok == "" {
		return 0
	}
	v, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return 0
	}
	return v
}

// computeNormalizedStats computes 20% Quality weapon DPS and armour defences with Socketed Mods removed.
// In Path of Exile 2, Quality is multiplicative on base stats while Runes pool additively with local % increased mods:
//   Displayed = Base * (1 + Quality/100) * (1 + (NativeInc + RuneInc)/100)
func computeNormalizedStats(raw rawGearProperties, snap Snapshot) NormalizedStats {
	var stats NormalizedStats

	// Uncorrupted items can be brought to 20% Quality; corrupted items keep their existing quality.
	currentQual := float64(snap.Quality)
	targetQual := currentQual
	if !snap.Corrupted && targetQual < 20 {
		targetQual = 20
	}
	qualRatio := (1.0 + targetQual/100.0) / (1.0 + currentQual/100.0)

	// Step 1: Weapon DPS normalization (pDPS, eDPS, Total DPS).
	if raw.attacksPerSec > 0 && (raw.physDamage.max > 0 || len(raw.elemDamages) > 0 || raw.chaosDamage.max > 0) {
		stats.HasWeaponStats = true

		// Exclude local attack speed runes if present (rare, e.g., Soul Core attack speed).
		nativeASInc := sumLocalIncreased(snap.NativeMods, "attack speed")
		runeASInc := sumLocalIncreased(snap.SocketedMods, "attack speed")
		aps := raw.attacksPerSec * stripAdditiveIncreasedRatio(nativeASInc, runeASInc)

		// Normalize Physical Damage: strip socketed % increased phys + flat phys runes, then scale to target quality.
		var pDPS float64
		if raw.physDamage.max > 0 {
			nativePhysInc := sumLocalIncreased(snap.NativeMods, "physical damage")
			runePhysInc := sumLocalIncreased(snap.SocketedMods, "physical damage")
			runeFlatPhys := sumFlatDamageAvg(snap.SocketedMods, "physical")

			// Convert displayed average phys back to unscaled base+flat, subtract flat rune damage,
			// then re-apply target quality and native local % increased only.
			displayedPhysAvg := raw.physDamage.avg()
			totalMult := (1.0 + currentQual/100.0) * (1.0 + (nativePhysInc+runePhysInc)/100.0)
			unscaledAvg := displayedPhysAvg/totalMult - runeFlatPhys
			if unscaledAvg < 0 {
				unscaledAvg = 0
			}
			normPhysAvg := unscaledAvg * (1.0 + targetQual/100.0) * (1.0 + nativePhysInc/100.0)
			pDPS = normPhysAvg * aps
		}

		// Normalize Elemental Damage: Quality does not scale elemental damage; subtract socketed elemental runes.
		var elemAvg float64
		for _, pair := range raw.elemDamages {
			elemAvg += pair.avg()
		}
		runeElemAvg := sumFlatDamageAvg(snap.SocketedMods, "fire") +
			sumFlatDamageAvg(snap.SocketedMods, "cold") +
			sumFlatDamageAvg(snap.SocketedMods, "lightning")
		if elemAvg -= runeElemAvg; elemAvg < 0 {
			elemAvg = 0
		}
		eDPS := elemAvg * aps

		// Normalize Chaos Damage: subtract socketed flat chaos runes.
		chaosAvg := raw.chaosDamage.avg() - sumFlatDamageAvg(snap.SocketedMods, "chaos")
		if chaosAvg < 0 {
			chaosAvg = 0
		}
		chaosDPS := chaosAvg * aps

		stats.PDPS = round1(pDPS)
		stats.EDPS = round1(eDPS)
		stats.TotalDPS = round1(pDPS + eDPS + chaosDPS)
	}

	// Step 2: Armour defence normalization (Armour, Evasion, Energy Shield).
	if raw.armour > 0 || raw.evasion > 0 || raw.energyShield > 0 {
		stats.HasArmourStats = true

		if raw.armour > 0 {
			nativeInc := sumLocalIncreased(snap.NativeMods, "armour")
			runeInc := sumLocalIncreased(snap.SocketedMods, "armour")
			norm := raw.armour * qualRatio * stripAdditiveIncreasedRatio(nativeInc, runeInc)
			stats.Armour = int(math.Round(norm))
		}
		if raw.evasion > 0 {
			nativeInc := sumLocalIncreased(snap.NativeMods, "evasion")
			runeInc := sumLocalIncreased(snap.SocketedMods, "evasion")
			norm := raw.evasion * qualRatio * stripAdditiveIncreasedRatio(nativeInc, runeInc)
			stats.Evasion = int(math.Round(norm))
		}
		if raw.energyShield > 0 {
			nativeInc := sumLocalIncreased(snap.NativeMods, "energy shield")
			runeInc := sumLocalIncreased(snap.SocketedMods, "energy shield")
			norm := raw.energyShield * qualRatio * stripAdditiveIncreasedRatio(nativeInc, runeInc)
			stats.EnergyShield = int(math.Round(norm))
		}
	}

	return stats
}

func stripAdditiveIncreasedRatio(nativeInc, runeInc float64) float64 {
	if runeInc == 0 {
		return 1.0
	}
	denom := 1.0 + (nativeInc+runeInc)/100.0
	if denom <= 0 {
		return 1.0
	}
	return (1.0 + nativeInc/100.0) / denom
}

// sumLocalIncreased totals local "% increased <stat>" percentages across mods (including hybrid mods
// such as "40% increased Armour, Evasion and Energy Shield") while rejecting non-local stats such as
// "Energy Shield Recharge Rate", "Armour Break Duration", or "Spell Physical Damage".
func sumLocalIncreased(mods []Modifier, target string) float64 {
	var total float64
	for _, m := range mods {
		match := incPctModRe.FindStringSubmatch(m.Text)
		if len(match) != 3 {
			continue
		}
		if !matchesLocalStatSubject(match[2], target) {
			continue
		}
		if v, err := strconv.ParseFloat(match[1], 64); err == nil {
			total += v
		}
	}
	return total
}

func matchesLocalStatSubject(rawSubject, target string) bool {
	subject := strings.ToLower(strings.TrimSpace(rawSubject))
	// Split compound local mods like "armour, evasion and energy shield" into exact clauses.
	parts := strings.Split(subject, " and ")
	for _, part := range parts {
		for _, clause := range strings.Split(part, ",") {
			clause = strings.TrimSpace(clause)
			if clause == target {
				return true
			}
			// Accept "evasion rating" as equivalent to "evasion".
			if target == "evasion" && clause == "evasion rating" {
				return true
			}
		}
	}
	return false
}

func sumFlatDamageAvg(mods []Modifier, damageType string) float64 {
	var total float64
	for _, m := range mods {
		match := flatAddsModRe.FindStringSubmatch(m.Text)
		if len(match) != 4 {
			continue
		}
		if !strings.EqualFold(match[3], damageType) {
			continue
		}
		lo, err1 := strconv.ParseFloat(match[1], 64)
		hi, err2 := strconv.ParseFloat(match[2], 64)
		if err1 == nil && err2 == nil {
			total += (lo + hi) / 2.0
		}
	}
	return total
}

func round1(v float64) float64 {
	// Guard against IEEE-754 drift (e.g., 456.74999999999994 -> 456.8) when rounding to 1 decimal.
	return math.Round((v+1e-9)*10) / 10
}
