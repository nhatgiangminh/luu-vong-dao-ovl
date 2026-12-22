package catalog

import (
	"fmt"
	"math"
	"strings"
)

// FormattedPrice holds the primary Display Currency string and an optional secondary equivalent.
type FormattedPrice struct {
	Primary   string
	Secondary string
	Currency  string
}

// FormatPrice converts an Exalted-normalized value into Chaos Orb, Exalted Orb, or Divine Orb
// according to user Display Currency preference ("auto", "chaos", "exalted", or "divine").
func FormatPrice(exaltedValue float64, rates Rates, preference string) FormattedPrice {
	if math.IsNaN(exaltedValue) || math.IsInf(exaltedValue, 0) || exaltedValue < 0 {
		return FormattedPrice{}
	}

	pref := strings.ToLower(strings.TrimSpace(preference))

	// Explicit currency preference overrides automatic denomination thresholds when the rate exists.
	switch pref {
	case "divine":
		if rates.ExaltedPerDivine > 0 {
			div := exaltedValue / rates.ExaltedPerDivine
			return FormattedPrice{
				Primary:   formatAmount(div) + " div",
				Secondary: formatAmount(exaltedValue) + " ex",
				Currency:  "divine",
			}
		}
	case "chaos":
		if rates.ExaltedPerChaos > 0 {
			chaos := exaltedValue / rates.ExaltedPerChaos
			return FormattedPrice{
				Primary:   formatAmount(chaos) + " chaos",
				Secondary: formatAmount(exaltedValue) + " ex",
				Currency:  "chaos",
			}
		}
	case "exalted":
		secondary := ""
		if rates.ExaltedPerDivine > 0 && exaltedValue >= rates.ExaltedPerDivine*0.5 {
			secondary = formatAmount(exaltedValue/rates.ExaltedPerDivine) + " div"
		} else if rates.ExaltedPerChaos > 0 && exaltedValue > 0 {
			secondary = formatAmount(exaltedValue/rates.ExaltedPerChaos) + " chaos"
		}
		return FormattedPrice{
			Primary:   formatAmount(exaltedValue) + " ex",
			Secondary: secondary,
			Currency:  "exalted",
		}
	}

	// Auto mode: >= 1 Divine -> Divine (with Exalted equivalent), sub-Exalted -> Chaos when available,
	// otherwise Exalted (with Divine equivalent when approaching 1 Divine, or Chaos equivalent).
	if rates.ExaltedPerDivine > 0 && exaltedValue >= rates.ExaltedPerDivine {
		div := exaltedValue / rates.ExaltedPerDivine
		return FormattedPrice{
			Primary:   formatAmount(div) + " div",
			Secondary: formatAmount(exaltedValue) + " ex",
			Currency:  "divine",
		}
	}

	if rates.ExaltedPerDivine > 0 && exaltedValue >= rates.ExaltedPerDivine*0.8 {
		div := exaltedValue / rates.ExaltedPerDivine
		return FormattedPrice{
			Primary:   formatAmount(exaltedValue) + " ex",
			Secondary: formatAmount(div) + " div",
			Currency:  "exalted",
		}
	}

	if rates.ExaltedPerChaos > 0 && exaltedValue > 0 && exaltedValue < 1.0 {
		chaos := exaltedValue / rates.ExaltedPerChaos
		if chaos >= 0.5 {
			return FormattedPrice{
				Primary:   formatAmount(chaos) + " chaos",
				Secondary: formatAmount(exaltedValue) + " ex",
				Currency:  "chaos",
			}
		}
	}

	secondary := ""
	if rates.ExaltedPerChaos > 0 && exaltedValue >= 1.0 {
		secondary = formatAmount(exaltedValue/rates.ExaltedPerChaos) + " chaos"
	}
	return FormattedPrice{
		Primary:   formatAmount(exaltedValue) + " ex",
		Secondary: secondary,
		Currency:  "exalted",
	}
}

// FormatRange formats a min–max Exalted price band (used for unidentified Unique base matches).
func FormatRange(minExalted, maxExalted float64, rates Rates, preference string) FormattedPrice {
	if minExalted <= 0 && maxExalted <= 0 {
		return FormattedPrice{}
	}
	if math.Abs(maxExalted-minExalted) < 1e-6 {
		return FormatPrice(minExalted, rates, preference)
	}

	low := FormatPrice(minExalted, rates, preference)
	high := FormatPrice(maxExalted, rates, preference)
	if low.Primary == high.Primary {
		return low
	}
	return FormattedPrice{
		Primary:  low.Primary + " – " + high.Primary,
		Currency: high.Currency,
	}
}

// formatAmount trims unnecessary trailing decimals while keeping tiny positive prices visible.
func formatAmount(v float64) string {
	switch {
	case v > 0 && v < 0.01:
		return "<0.01"
	case v >= 100:
		return fmt.Sprintf("%.0f", math.Round(v))
	case v >= 10:
		return trimZeros(fmt.Sprintf("%.1f", v))
	default:
		return trimZeros(fmt.Sprintf("%.2f", v))
	}
}

func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}
