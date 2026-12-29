package lootfilter

import (
	"fmt"
	"regexp"
	"strings"
)

// baseStyleRole identifies the semantic item or decorator group of a NeverSink/FilterBlade
// (or Built-in Minimal PoE2) rule block for non-destructive Base Filter theme restyling.
type baseStyleRole string

const (
	roleApex            baseStyleRole = "apex"
	roleWaystoneHigh    baseStyleRole = "waystone_high"
	roleWaystoneRegular baseStyleRole = "waystone_regular"
	roleRareHigh        baseStyleRole = "rare_high"
	roleRareRegular     baseStyleRole = "rare_regular"
	roleCraftingHigh    baseStyleRole = "crafting_high"
	roleCraftingRegular baseStyleRole = "crafting_regular"
	roleGem             baseStyleRole = "gem"
	roleJewel           baseStyleRole = "jewel"
	roleFlaskCharm      baseStyleRole = "flask_charm"
	roleGoldLarge       baseStyleRole = "gold_large"
	roleGoldSmall       baseStyleRole = "gold_small"
	roleUniqueHigh      baseStyleRole = "unique_high"
	roleUniqueRegular   baseStyleRole = "unique_regular"
	roleMechanicBreach  baseStyleRole = "mechanic_breach"
	roleMechanicRitual  baseStyleRole = "mechanic_ritual"
	roleMechanicAbyss   baseStyleRole = "mechanic_abyss"
	roleEconomyHigh     baseStyleRole = "economy_high"
	roleEconomyMid      baseStyleRole = "economy_mid"
	roleEconomyC        baseStyleRole = "economy_c"
	roleEconomyLow      baseStyleRole = "economy_low"
	roleDecoCorrupt     baseStyleRole = "deco_corrupt"
	roleDecoILvl82      baseStyleRole = "deco_ilvl82"
	roleDecoWaystoneUp  baseStyleRole = "deco_waystone_up"
	roleDecoSalvage     baseStyleRole = "deco_salvage"
	roleDecoHighlight   baseStyleRole = "deco_highlight"
	roleDecoResetMagic  baseStyleRole = "deco_reset_magic"
	roleDecoResetNormal baseStyleRole = "deco_reset_normal"
	roleHideMuted       baseStyleRole = "hide_muted"
)

type baseRoleStyle struct {
	BgColor     RGBA
	TextColor   RGBA
	BorderColor RGBA
	BeamColor   string
	IconColor   string
}

var (
	nsTypeTagRe = regexp.MustCompile(`\$type->(\S+)`)
	nsTierTagRe = regexp.MustCompile(`\$tier->(\S+)`)
	nsBangTagRe = regexp.MustCompile(`(?:^|\s)(![A-Za-z0-9_]+)`)
)

// RestyleBaseFilter rewrites visual color directives on tagged NeverSink/FilterBlade
// and Built-in Minimal PoE2 blocks inside baseContent to match themeID and labelStartTier (ADR 0006).
//
// For blocks at or above labelStartTier, existing SetBackgroundColor, SetTextColor,
// SetBorderColor, PlayEffect color, and MinimapIcon color directives are rewritten in-place.
//
// For blocks below labelStartTier, opaque SetBackgroundColor and SetBorderColor directives are
// stripped so PoE2 renders its native stock dark plate without border leakage (including Continue
// decorators), while explicit alpha-0 reset directives (such as !utility_decoremover* and Hide
// transparent backgrounds) are preserved verbatim. Existing SetTextColor is rewritten to match
// the block's final active PlayEffect beam color, or stripped when beamless/hidden.
//
// Invariants:
//   - Untagged hand-written blocks pass through byte-for-byte untouched.
//   - Conditions, Show/Hide/Minimal, Continue, SetFontSize, MinimapIcon size/shape,
//     PlayAlertSound, CustomAlertSound, and comments are preserved verbatim.
//   - Missing directives are NEVER injected.
func RestyleBaseFilter(baseContent string, themeID string, labelStartTier string) string {
	if strings.TrimSpace(baseContent) == "" {
		return baseContent
	}

	palette := basePaletteForTheme(NormalizeThemeID(themeID))
	startRank := TierRank(NormalizeLabelStartTier(labelStartTier))
	lines := strings.Split(baseContent, "\n")
	out := make([]string, 0, len(lines))

	// Process block-by-block so below-threshold blocks can inspect whether an active PlayEffect
	// exists anywhere in the block before deciding how to handle SetTextColor.
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if !isBlockHeaderLine(line, trimmed) {
			out = append(out, line)
			i++
			continue
		}

		// Collect the contiguous body lines belonging to this filter block.
		blockEnd := i + 1
		for blockEnd < len(lines) {
			nextLine := lines[blockEnd]
			nextTrim := strings.TrimSpace(nextLine)
			if isBlockHeaderLine(nextLine, nextTrim) || nextTrim == "" ||
				(!strings.HasPrefix(nextLine, " ") && !strings.HasPrefix(nextLine, "\t") && strings.HasPrefix(nextTrim, "#")) {
				break
			}
			blockEnd++
		}

		role, ok := classifyBaseBlockHeader(trimmed)
		style, exists := palette[role]
		if !ok || !exists {
			// Untagged hand-written block: copy verbatim.
			out = append(out, lines[i:blockEnd]...)
			i = blockEnd
			continue
		}

		// Keep block header line verbatim.
		out = append(out, line)

		boxStyled := TierRank(roleTierID(role)) >= startRank
		var (
			beamText    RGBA
			hasBeamText bool
		)
		if !boxStyled && !hasPoEBlockKeyword(trimmed, "Hide") {
			beamText, hasBeamText = resolveBlockBeamTextColor(lines[i+1:blockEnd], style)
		}

		for _, bodyLine := range lines[i+1 : blockEnd] {
			if strings.HasPrefix(strings.TrimSpace(bodyLine), "#") {
				out = append(out, bodyLine)
				continue
			}
			if rewritten, keep := restyleDirectiveLine(bodyLine, style, boxStyled, beamText, hasBeamText); keep {
				out = append(out, rewritten)
			}
		}
		i = blockEnd
	}

	return strings.Join(out, "\n")
}

// roleTierID maps every Base Filter semantic role (including Continue decorators) onto
// the same 6-tier S-E priority scale as NeverSink & Economy Tiers.
func roleTierID(role baseStyleRole) string {
	switch role {
	case roleApex:
		return TierS
	case roleWaystoneHigh, roleUniqueHigh, roleRareHigh, roleCraftingHigh,
		roleMechanicBreach, roleMechanicRitual, roleMechanicAbyss, roleEconomyHigh,
		roleDecoCorrupt, roleDecoILvl82, roleDecoWaystoneUp:
		return TierA
	case roleWaystoneRegular, roleGem, roleJewel, roleUniqueRegular, roleEconomyMid,
		roleDecoHighlight, roleDecoSalvage:
		return TierB
	case roleRareRegular, roleCraftingRegular, roleGoldLarge, roleEconomyC:
		return TierC
	case roleFlaskCharm, roleEconomyLow:
		return TierD
	default:
		return TierE
	}
}

func resolveBlockBeamTextColor(bodyLines []string, style baseRoleStyle) (RGBA, bool) {
	var (
		beamText    RGBA
		hasBeamText bool
	)
	for _, line := range bodyLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		codePart := trimmed
		if hashIdx := strings.IndexByte(codePart, '#'); hashIdx >= 0 {
			codePart = strings.TrimRight(codePart[:hashIdx], " \t")
		}
		fields := strings.Fields(codePart)
		if len(fields) < 2 || fields[0] != "PlayEffect" {
			continue
		}
		// Last PlayEffect directive in a PoE2 block wins (e.g., PlayEffect Blue then PlayEffect None).
		if strings.EqualFold(fields[1], "None") {
			beamText = RGBA{}
			hasBeamText = false
			continue
		}
		beamTok := canonicalColor(style.BeamColor)
		if beamTok == "" {
			beamTok = canonicalColor(fields[1])
		}
		beamText, hasBeamText = BeamTextColor(beamTok)
	}
	return beamText, hasBeamText
}

func isBlockHeaderLine(rawLine, trimmed string) bool {
	if strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t") {
		return false
	}
	return hasPoEBlockKeyword(trimmed, "Show") ||
		hasPoEBlockKeyword(trimmed, "Hide") ||
		hasPoEBlockKeyword(trimmed, "Minimal")
}

// classifyBaseBlockHeader inspects NeverSink/FilterBlade semantic comments ($type->, $tier->, !token)
// on a block header line. Returns (_, false) for untagged hand-written blocks so they stay untouched.
func classifyBaseBlockHeader(headerLine string) (baseStyleRole, bool) {
	hashIdx := strings.IndexByte(headerLine, '#')
	if hashIdx < 0 {
		return "", false
	}
	comment := headerLine[hashIdx+1:]

	typeTag := ""
	if m := nsTypeTagRe.FindStringSubmatch(comment); len(m) == 2 {
		typeTag = strings.ToLower(m[1])
	}
	tierTag := ""
	if m := nsTierTagRe.FindStringSubmatch(comment); len(m) == 2 {
		tierTag = strings.ToLower(m[1])
	}
	bangTag := ""
	if m := nsBangTagRe.FindStringSubmatch(comment); len(m) == 2 {
		bangTag = strings.ToLower(m[1])
	}

	// Strict safety guard: skip untagged hand-written blocks completely.
	if typeTag == "" && bangTag == "" {
		return "", false
	}

	// Step 1: Classify explicit Continue decorator tokens first so decorator overlays keep exact roles.
	switch {
	case bangTag == "!exotics_corrupt" || bangTag == "!exotics_corrupthigh":
		return roleDecoCorrupt, true
	case bangTag == "!itemproperty_level82" || bangTag == "!itemproperty_toplevelbased1":
		return roleDecoILvl82, true
	case bangTag == "!maps_decotierupgrade":
		return roleDecoWaystoneUp, true
	case bangTag == "!maps_deco1" || bangTag == "!maps_deco2":
		// High-tier Waystone border decorators feed into !maps_regularhigh / !maps_regularhighest (which omit SetBorderColor).
		return roleWaystoneHigh, true
	case strings.HasPrefix(bangTag, "!maps_deco"):
		return roleWaystoneRegular, true
	case strings.HasPrefix(bangTag, "!itemproperty_salvage"):
		return roleDecoSalvage, true
	case bangTag == "!utility_decoremovermagic":
		return roleDecoResetMagic, true
	case bangTag == "!utility_decoremovernormal":
		return roleDecoResetNormal, true
	case bangTag == "!gear_decojewellery" || bangTag == "!utility_basicraredecorator":
		return roleDecoHighlight, true
	}

	// Step 2: Classify Apex / Jackpot S-tier drops (all NeverSink !apex_* / !uniques_x blocks carry SetBackgroundColor).
	if strings.HasPrefix(bangTag, "!apex_") || bangTag == "!exotics_identifiedmod" || bangTag == "!uniques_x" {
		return roleApex, true
	}

	// Step 3: Classify Hide layers, minimized utility rules, and E-tier/supply economy drops.
	if typeTag == "hidelayer" || bangTag == "!utility_minimize" ||
		bangTag == "!currency_e" || strings.HasPrefix(bangTag, "!currency_supply") {
		return roleHideMuted, true
	}

	// Step 4: Classify Gold, Waystones, Gems, Jewels/Relics, and Flasks/Charms.
	if typeTag == "gold" || strings.HasPrefix(bangTag, "!gold_") {
		if strings.Contains(tierTag, "stack3") || strings.Contains(tierTag, "stack4") ||
			strings.Contains(bangTag, "huge") || strings.Contains(bangTag, "large") {
			return roleGoldLarge, true
		}
		return roleGoldSmall, true
	}
	if typeTag == "waystones" || strings.HasPrefix(typeTag, "maplike") || strings.HasPrefix(bangTag, "!maps_") {
		if strings.Contains(bangTag, "high") || strings.Contains(bangTag, "special") ||
			strings.Contains(tierTag, "high") || strings.Contains(tierTag, "special") {
			return roleWaystoneHigh, true
		}
		return roleWaystoneRegular, true
	}
	if strings.HasPrefix(typeTag, "gems") || strings.HasPrefix(bangTag, "!typebased_gems") {
		return roleGem, true
	}
	if strings.HasPrefix(typeTag, "jewels") || strings.HasPrefix(typeTag, "relics") {
		return roleJewel, true
	}
	if bangTag == "!typebased_flaskcharms" || strings.Contains(typeTag, "flask") || strings.Contains(typeTag, "charm") {
		return roleFlaskCharm, true
	}

	// Step 5: Classify Fallback Economy (Uniques, League Mechanics, Currencies, Fragments, Tablets, Sockets).
	if typeTag == "uniques" || strings.HasPrefix(bangTag, "!uniques_") {
		if bangTag == "!uniques_a" || bangTag == "!uniques_exceptional" || bangTag == "!uniques_xbossdrop" ||
			strings.Contains(tierTag, "t1") || strings.Contains(tierTag, "t2") {
			return roleUniqueHigh, true
		}
		return roleUniqueRegular, true
	}
	if typeTag == "currency->catalysts" || typeTag == "currency->splinter" || strings.Contains(tierTag, "breach") {
		return roleMechanicBreach, true
	}
	if typeTag == "currency->omen" || strings.Contains(tierTag, "ritual") {
		return roleMechanicRitual, true
	}
	if strings.Contains(typeTag, "abyss") || strings.Contains(tierTag, "abyss") {
		return roleMechanicAbyss, true
	}
	if bangTag == "!currency_a" || bangTag == "!fragments_a" || bangTag == "!xeno_a" {
		return roleEconomyHigh, true
	}
	if bangTag == "!currency_b" || bangTag == "!fragments_b" || bangTag == "!xeno_b" {
		return roleEconomyMid, true
	}
	if bangTag == "!currency_c" || bangTag == "!fragments_c" || bangTag == "!xeno_c" {
		return roleEconomyC, true
	}
	if bangTag == "!currency_d" || bangTag == "!fragments_d" || bangTag == "!xeno_d" {
		return roleEconomyLow, true
	}
	if typeTag == "xenotiering" {
		return roleEconomyHigh, true
	}
	if strings.HasPrefix(typeTag, "currency->emotions") || strings.HasPrefix(typeTag, "currency->essence") ||
		strings.HasPrefix(typeTag, "fragments") || strings.HasPrefix(typeTag, "sockets") ||
		typeTag == "verisium" || typeTag == "artifact" ||
		strings.HasPrefix(typeTag, "miscmap") || strings.HasPrefix(typeTag, "specialcurrency") {
		return roleEconomyC, true
	}
	if strings.HasPrefix(typeTag, "currency") || strings.HasPrefix(bangTag, "!currency_") ||
		strings.HasPrefix(bangTag, "!fragments_") || bangTag == "!utility_unknownitem" ||
		typeTag == "anyremaining" || typeTag == "questlikeexception" || typeTag == "legacytemp" {
		return roleEconomyLow, true
	}

	// Step 6: Classify Rare Gear & Jewellery vs Magic/Normal Crafting & Exotic Bases.
	if bangTag == "!exotics_btier" || bangTag == "!itemproperty_achancing" ||
		strings.HasPrefix(typeTag, "exotic") || typeTag == "chancing" || typeTag == "special->alwaysshow" {
		return roleCraftingHigh, true
	}
	if bangTag == "!exotics_ctier" || strings.HasPrefix(typeTag, "endgame->normalcraft") ||
		typeTag == "ut->magic" || strings.HasPrefix(typeTag, "leveling->normalmagic") ||
		strings.HasPrefix(typeTag, "leveling->magic") || strings.HasPrefix(typeTag, "leveling->firstlevels") ||
		strings.HasPrefix(typeTag, "decorators->leveling->magic") ||
		typeTag == "endgame->salvagable" || typeTag == "leveling->salvagable" {
		return roleCraftingRegular, true
	}
	if bangTag == "!gear_jewellery1" || bangTag == "!gear_jewellery2" || bangTag == "!gear_tieredjewellery" ||
		strings.HasPrefix(bangTag, "!gear_highlight") ||
		strings.HasPrefix(typeTag, "rr->jewellery") || typeTag == "endgame->jewellery" {
		return roleRareHigh, true
	}
	if strings.HasPrefix(typeTag, "ut->rare") || strings.HasPrefix(typeTag, "rr") ||
		strings.HasPrefix(typeTag, "leveling->rare") || strings.HasPrefix(typeTag, "rare->") ||
		strings.HasPrefix(typeTag, "decorators->rare") || strings.HasPrefix(typeTag, "leveling->decorators->rare") ||
		strings.HasPrefix(bangTag, "!gear_") {
		return roleRareRegular, true
	}

	return "", false
}

// restyleDirectiveLine handles visual directives in-place for both boxed (boxStyled=true)
// and minimal stock-plate (boxStyled=false) blocks while preserving indentation, inline
// comments, PlayEffect Temp, MinimapIcon size/shape, and explicit alpha-0 reset lines.
func restyleDirectiveLine(line string, style baseRoleStyle, boxStyled bool, beamText RGBA, hasBeamText bool) (string, bool) {
	indentLen := len(line) - len(strings.TrimLeft(line, " \t"))
	indent := line[:indentLen]
	rest := line[indentLen:]

	// Split optional trailing inline comment so comments are preserved intact.
	codePart := rest
	commentPart := ""
	if hashIdx := strings.IndexByte(rest, '#'); hashIdx >= 0 {
		codePart = strings.TrimRight(rest[:hashIdx], " \t")
		commentPart = " " + rest[hashIdx:]
	}

	fields := strings.Fields(codePart)
	if len(fields) < 2 {
		return line, true
	}

	switch fields[0] {
	case "SetBackgroundColor":
		// Always preserve explicit transparent backgrounds (alpha == 0) used by NeverSink reset/hide rules.
		if len(fields) >= 5 && fields[4] == "0" {
			return line, true
		}
		if !boxStyled {
			return "", false
		}
		c := style.BgColor.Clamp()
		return fmt.Sprintf("%sSetBackgroundColor %d %d %d %d%s", indent, c.R, c.G, c.B, c.A, commentPart), true

	case "SetTextColor":
		if !boxStyled {
			if !hasBeamText {
				return "", false
			}
			c := beamText.Clamp()
			return fmt.Sprintf("%sSetTextColor %d %d %d %d%s", indent, c.R, c.G, c.B, c.A, commentPart), true
		}
		c := style.TextColor.Clamp()
		return fmt.Sprintf("%sSetTextColor %d %d %d %d%s", indent, c.R, c.G, c.B, c.A, commentPart), true

	case "SetBorderColor":
		// Preserve explicit alpha-0 borders in minimal mode (so !utility_decoremover* resets survive)
		// and in boxed mode when the original rule explicitly hid its border.
		if len(fields) >= 5 && fields[4] == "0" && (!boxStyled || style.BorderColor.A > 0) {
			return line, true
		}
		if !boxStyled {
			return "", false
		}
		c := style.BorderColor.Clamp()
		return fmt.Sprintf("%sSetBorderColor %d %d %d %d%s", indent, c.R, c.G, c.B, c.A, commentPart), true

	case "PlayEffect":
		// Preserve explicit PlayEffect None directives verbatim (used by decorator-remover/hide blocks).
		if strings.EqualFold(fields[1], "None") {
			return line, true
		}
		colorTok := canonicalColor(style.BeamColor)
		if colorTok == "" {
			return line, true
		}
		// Preserve optional "Temp" modifier on PlayEffect.
		if len(fields) >= 3 && strings.EqualFold(fields[2], "Temp") {
			return fmt.Sprintf("%sPlayEffect %s Temp%s", indent, colorTok, commentPart), true
		}
		return fmt.Sprintf("%sPlayEffect %s%s", indent, colorTok, commentPart), true

	case "MinimapIcon":
		// Format: MinimapIcon <Size> <Color> <Shape> — replace ONLY <Color>, keeping <Size> and <Shape> verbatim.
		// Preserve explicit MinimapIcon -1 (icon suppression) untouched.
		if len(fields) < 4 || fields[1] == "-1" {
			return line, true
		}
		colorTok := canonicalColor(style.IconColor)
		if colorTok == "" {
			colorTok = canonicalColor(style.BeamColor)
		}
		if colorTok == "" {
			return line, true
		}
		return fmt.Sprintf("%sMinimapIcon %s %s %s%s", indent, fields[1], colorTok, fields[3], commentPart), true

	default:
		return line, true
	}
}

func basePreviewForTheme(themeID string) []BasePreviewSwatch {
	p := basePaletteForTheme(themeID)
	mk := func(label, category string, role baseStyleRole) BasePreviewSwatch {
		s := p[role]
		return BasePreviewSwatch{
			Label:       label,
			Category:    category,
			TierID:      roleTierID(role),
			BgColor:     s.BgColor,
			TextColor:   s.TextColor,
			BorderColor: s.BorderColor,
			BeamColor:   s.BeamColor,
		}
	}
	return []BasePreviewSwatch{
		mk("APEX DROP", "Apex / T0", roleApex),
		mk("WAYSTONE T15", "Waystones", roleWaystoneHigh),
		mk("RARE GEAR", "Rare Gear", roleRareHigh),
		mk("CRAFTING BASE", "Crafting Bases", roleCraftingHigh),
		mk("UNCUT GEM", "Gems", roleGem),
		mk("5000 GOLD", "Gold", roleGoldLarge),
	}
}

func basePaletteForTheme(themeID string) map[baseStyleRole]baseRoleStyle {
	switch NormalizeThemeID(themeID) {
	case ThemeWraeclastClassic:
		return wraeclastClassicBasePalette()
	case ThemeVaalArcana:
		return vaalArcanaBasePalette()
	default:
		return obsidianGoldBasePalette()
	}
}

// obsidianGoldBasePalette aligns NeverSink/FilterBlade base drops with the Obsidian & Gold theme
// while keeping all 8 item categories visually distinct at a glance.
func obsidianGoldBasePalette() map[baseStyleRole]baseRoleStyle {
	return map[baseStyleRole]baseRoleStyle{
		roleApex:            {BgColor: RGBA{245, 198, 66, 250}, TextColor: RGBA{15, 12, 10, 255}, BorderColor: RGBA{255, 250, 230, 255}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleWaystoneHigh:    {BgColor: RGBA{8, 36, 32, 245}, TextColor: RGBA{110, 231, 183, 255}, BorderColor: RGBA{45, 212, 191, 255}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleWaystoneRegular: {BgColor: RGBA{17, 24, 39, 235}, TextColor: RGBA{241, 245, 249, 255}, BorderColor: RGBA{148, 163, 184, 225}, BeamColor: "White", IconColor: "White"},
		roleRareHigh:        {BgColor: RGBA{33, 27, 17, 240}, TextColor: RGBA{244, 208, 120, 255}, BorderColor: RGBA{200, 155, 60, 235}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleRareRegular:     {BgColor: RGBA{23, 20, 16, 225}, TextColor: RGBA{234, 224, 204, 255}, BorderColor: RGBA{156, 124, 62, 205}, BeamColor: "Brown", IconColor: "Yellow"},
		roleCraftingHigh:    {BgColor: RGBA{16, 36, 58, 240}, TextColor: RGBA{94, 242, 200, 255}, BorderColor: RGBA{45, 212, 191, 240}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleCraftingRegular: {BgColor: RGBA{11, 24, 41, 230}, TextColor: RGBA{125, 211, 252, 255}, BorderColor: RGBA{56, 189, 248, 210}, BeamColor: "Blue", IconColor: "Blue"},
		roleGem:             {BgColor: RGBA{8, 33, 26, 240}, TextColor: RGBA{94, 234, 212, 255}, BorderColor: RGBA{20, 184, 166, 235}, BeamColor: "Cyan", IconColor: "Green"},
		roleJewel:           {BgColor: RGBA{19, 22, 48, 240}, TextColor: RGBA{147, 197, 253, 255}, BorderColor: RGBA{96, 165, 250, 235}, BeamColor: "Blue", IconColor: "Blue"},
		roleFlaskCharm:      {BgColor: RGBA{20, 23, 29, 225}, TextColor: RGBA{203, 213, 225, 255}, BorderColor: RGBA{100, 116, 139, 205}, BeamColor: "Grey", IconColor: "White"},
		roleGoldLarge:       {BgColor: RGBA{24, 20, 12, 225}, TextColor: RGBA{245, 208, 118, 255}, BorderColor: RGBA{180, 140, 60, 200}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleGoldSmall:       {BgColor: RGBA{18, 16, 11, 185}, TextColor: RGBA{230, 199, 117, 235}, BorderColor: RGBA{120, 96, 48, 150}},
		roleUniqueHigh:      {BgColor: RGBA{34, 18, 10, 245}, TextColor: RGBA{251, 191, 36, 255}, BorderColor: RGBA{245, 158, 11, 245}, BeamColor: "Orange", IconColor: "Orange"},
		roleUniqueRegular:   {BgColor: RGBA{26, 14, 10, 235}, TextColor: RGBA{251, 146, 60, 255}, BorderColor: RGBA{194, 95, 36, 220}, BeamColor: "Orange", IconColor: "Orange"},
		roleMechanicBreach:  {BgColor: RGBA{24, 12, 36, 240}, TextColor: RGBA{216, 180, 254, 255}, BorderColor: RGBA{168, 85, 247, 235}, BeamColor: "Purple", IconColor: "Purple"},
		roleMechanicRitual:  {BgColor: RGBA{34, 12, 16, 240}, TextColor: RGBA{252, 165, 165, 255}, BorderColor: RGBA{239, 68, 68, 235}, BeamColor: "Red", IconColor: "Red"},
		roleMechanicAbyss:   {BgColor: RGBA{10, 30, 18, 240}, TextColor: RGBA{134, 239, 172, 255}, BorderColor: RGBA{34, 197, 94, 235}, BeamColor: "Green", IconColor: "Green"},
		roleEconomyHigh:     {BgColor: RGBA{7, 28, 26, 245}, TextColor: RGBA{94, 242, 200, 255}, BorderColor: RGBA{45, 212, 191, 255}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleEconomyMid:      {BgColor: RGBA{12, 20, 38, 240}, TextColor: RGBA{125, 211, 252, 255}, BorderColor: RGBA{56, 189, 248, 255}, BeamColor: "Blue", IconColor: "Blue"},
		roleEconomyC:        {BgColor: RGBA{18, 20, 26, 225}, TextColor: RGBA{226, 232, 240, 255}, BorderColor: RGBA{180, 154, 114, 215}, BeamColor: "White", IconColor: "White"},
		roleEconomyLow:      {BgColor: RGBA{15, 17, 22, 205}, TextColor: RGBA{186, 196, 210, 245}, BorderColor: RGBA{110, 122, 138, 185}, BeamColor: "Grey", IconColor: "Grey"},
		roleDecoCorrupt:     {BgColor: RGBA{28, 10, 12, 235}, TextColor: RGBA{252, 165, 165, 255}, BorderColor: RGBA{220, 38, 38, 245}},
		roleDecoILvl82:      {BgColor: RGBA{24, 20, 12, 235}, TextColor: RGBA{250, 204, 21, 255}, BorderColor: RGBA{212, 175, 55, 230}},
		roleDecoWaystoneUp:  {BgColor: RGBA{24, 20, 12, 240}, TextColor: RGBA{245, 198, 66, 255}, BorderColor: RGBA{245, 198, 66, 250}},
		roleDecoSalvage:     {BgColor: RGBA{18, 20, 26, 225}, TextColor: RGBA{203, 213, 225, 255}, BorderColor: RGBA{203, 213, 225, 220}},
		roleDecoHighlight:   {BgColor: RGBA{20, 18, 14, 225}, TextColor: RGBA{244, 208, 120, 255}, BorderColor: RGBA{200, 155, 60, 225}},
		roleDecoResetMagic:  {BgColor: RGBA{11, 24, 41, 230}, TextColor: RGBA{125, 211, 252, 255}, BorderColor: RGBA{20, 24, 34, 220}},
		roleDecoResetNormal: {BgColor: RGBA{18, 20, 26, 225}, TextColor: RGBA{203, 213, 225, 255}, BorderColor: RGBA{20, 24, 34, 220}},
		roleHideMuted:       {BgColor: RGBA{12, 14, 18, 180}, TextColor: RGBA{148, 163, 184, 220}, BorderColor: RGBA{71, 85, 105, 150}},
	}
}

// wraeclastClassicBasePalette mirrors Path of Exile 2's stock dark translucent plates with
// bright category-matched text, matching PlayEffect beams, borderless everyday loot, and a
// pure-white plate reserved exclusively for Apex/Divine+ drops.
func wraeclastClassicBasePalette() map[baseStyleRole]baseRoleStyle {
	return map[baseStyleRole]baseRoleStyle{
		roleApex:            {BgColor: RGBA{255, 255, 255, 255}, TextColor: RGBA{204, 34, 110, 255}, BorderColor: RGBA{255, 255, 255, 255}, BeamColor: "Pink", IconColor: "Pink"},
		roleWaystoneHigh:    {BgColor: RGBA{6, 6, 6, 238}, TextColor: RGBA{255, 255, 255, 255}, BorderColor: RGBA{235, 235, 235, 235}, BeamColor: "White", IconColor: "White"},
		roleWaystoneRegular: {BgColor: RGBA{6, 6, 6, 228}, TextColor: RGBA{240, 240, 240, 255}, BorderColor: RGBA{180, 180, 180, 200}, BeamColor: "White", IconColor: "White"},
		roleRareHigh:        {BgColor: RGBA{6, 6, 6, 232}, TextColor: RGBA{255, 255, 119, 255}, BorderColor: RGBA{215, 175, 65, 205}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleRareRegular:     {BgColor: RGBA{4, 4, 4, 218}, TextColor: RGBA{228, 206, 120, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleCraftingHigh:    {BgColor: RGBA{6, 8, 12, 232}, TextColor: RGBA{92, 196, 235, 255}, BorderColor: RGBA{68, 156, 210, 215}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleCraftingRegular: {BgColor: RGBA{6, 8, 12, 220}, TextColor: RGBA{120, 168, 255, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Blue", IconColor: "Blue"},
		roleGem:             {BgColor: RGBA{4, 10, 10, 230}, TextColor: RGBA{45, 212, 191, 255}, BorderColor: RGBA{27, 162, 155, 210}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleJewel:           {BgColor: RGBA{6, 8, 16, 230}, TextColor: RGBA{112, 165, 255, 255}, BorderColor: RGBA{88, 136, 235, 205}, BeamColor: "Blue", IconColor: "Blue"},
		roleFlaskCharm:      {BgColor: RGBA{6, 6, 6, 215}, TextColor: RGBA{218, 218, 218, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "White", IconColor: "White"},
		roleGoldLarge:       {BgColor: RGBA{0, 0, 0, 215}, TextColor: RGBA{235, 212, 152, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleGoldSmall:       {BgColor: RGBA{0, 0, 0, 185}, TextColor: RGBA{214, 192, 138, 240}, BorderColor: RGBA{0, 0, 0, 0}},
		roleUniqueHigh:      {BgColor: RGBA{6, 6, 6, 236}, TextColor: RGBA{232, 122, 53, 255}, BorderColor: RGBA{220, 118, 52, 230}, BeamColor: "Orange", IconColor: "Orange"},
		roleUniqueRegular:   {BgColor: RGBA{6, 6, 6, 225}, TextColor: RGBA{220, 112, 46, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Orange", IconColor: "Orange"},
		roleMechanicBreach:  {BgColor: RGBA{6, 4, 8, 234}, TextColor: RGBA{200, 80, 216, 255}, BorderColor: RGBA{150, 56, 175, 205}, BeamColor: "Purple", IconColor: "Purple"},
		roleMechanicRitual:  {BgColor: RGBA{8, 4, 4, 234}, TextColor: RGBA{216, 56, 56, 255}, BorderColor: RGBA{168, 36, 42, 205}, BeamColor: "Red", IconColor: "Red"},
		roleMechanicAbyss:   {BgColor: RGBA{4, 8, 4, 234}, TextColor: RGBA{100, 216, 56, 255}, BorderColor: RGBA{68, 168, 42, 205}, BeamColor: "Green", IconColor: "Green"},
		roleEconomyHigh:     {BgColor: RGBA{12, 6, 8, 238}, TextColor: RGBA{224, 72, 72, 255}, BorderColor: RGBA{176, 36, 48, 230}, BeamColor: "Red", IconColor: "Red"},
		roleEconomyMid:      {BgColor: RGBA{8, 8, 8, 230}, TextColor: RGBA{240, 196, 68, 255}, BorderColor: RGBA{168, 132, 42, 190}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleEconomyC:        {BgColor: RGBA{6, 8, 10, 220}, TextColor: RGBA{142, 214, 222, 255}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleEconomyLow:      {BgColor: RGBA{4, 4, 6, 205}, TextColor: RGBA{205, 192, 160, 245}, BorderColor: RGBA{0, 0, 0, 0}, BeamColor: "Grey", IconColor: "Grey"},
		roleDecoCorrupt:     {BgColor: RGBA{10, 4, 4, 230}, TextColor: RGBA{224, 72, 72, 255}, BorderColor: RGBA{220, 48, 48, 235}},
		roleDecoILvl82:      {BgColor: RGBA{8, 8, 6, 230}, TextColor: RGBA{248, 206, 72, 255}, BorderColor: RGBA{205, 165, 52, 210}},
		roleDecoWaystoneUp:  {BgColor: RGBA{6, 6, 6, 238}, TextColor: RGBA{255, 255, 255, 255}, BorderColor: RGBA{232, 122, 53, 240}},
		roleDecoSalvage:     {BgColor: RGBA{6, 6, 6, 220}, TextColor: RGBA{210, 210, 210, 255}, BorderColor: RGBA{196, 196, 196, 205}},
		roleDecoHighlight:   {BgColor: RGBA{6, 6, 6, 225}, TextColor: RGBA{240, 208, 112, 255}, BorderColor: RGBA{210, 185, 95, 200}},
		roleDecoResetMagic:  {BgColor: RGBA{6, 8, 12, 220}, TextColor: RGBA{120, 168, 255, 255}, BorderColor: RGBA{0, 0, 0, 0}},
		roleDecoResetNormal: {BgColor: RGBA{4, 4, 4, 210}, TextColor: RGBA{200, 200, 200, 255}, BorderColor: RGBA{0, 0, 0, 0}},
		roleHideMuted:       {BgColor: RGBA{0, 0, 0, 185}, TextColor: RGBA{170, 158, 130, 220}, BorderColor: RGBA{0, 0, 0, 0}},
	}
}

// vaalArcanaBasePalette styles NeverSink/FilterBlade base drops in deep violet, magenta, and crimson.
func vaalArcanaBasePalette() map[baseStyleRole]baseRoleStyle {
	return map[baseStyleRole]baseRoleStyle{
		roleApex:            {BgColor: RGBA{220, 38, 38, 252}, TextColor: RGBA{255, 251, 235, 255}, BorderColor: RGBA{253, 224, 71, 255}, BeamColor: "Red", IconColor: "Red"},
		roleWaystoneHigh:    {BgColor: RGBA{43, 13, 30, 245}, TextColor: RGBA{252, 231, 243, 255}, BorderColor: RGBA{244, 63, 94, 245}, BeamColor: "Pink", IconColor: "Pink"},
		roleWaystoneRegular: {BgColor: RGBA{24, 19, 43, 235}, TextColor: RGBA{233, 213, 255, 255}, BorderColor: RGBA{168, 85, 247, 225}, BeamColor: "Purple", IconColor: "Purple"},
		roleRareHigh:        {BgColor: RGBA{40, 19, 54, 240}, TextColor: RGBA{249, 168, 212, 255}, BorderColor: RGBA{236, 72, 153, 235}, BeamColor: "Pink", IconColor: "Pink"},
		roleRareRegular:     {BgColor: RGBA{27, 16, 38, 225}, TextColor: RGBA{253, 230, 138, 255}, BorderColor: RGBA{192, 132, 252, 205}, BeamColor: "Purple", IconColor: "Purple"},
		roleCraftingHigh:    {BgColor: RGBA{21, 16, 48, 240}, TextColor: RGBA{196, 181, 253, 255}, BorderColor: RGBA{139, 92, 246, 240}, BeamColor: "Purple", IconColor: "Purple"},
		roleCraftingRegular: {BgColor: RGBA{18, 14, 38, 230}, TextColor: RGBA{167, 139, 250, 255}, BorderColor: RGBA{124, 58, 237, 210}, BeamColor: "Purple", IconColor: "Purple"},
		roleGem:             {BgColor: RGBA{18, 28, 41, 240}, TextColor: RGBA{103, 232, 249, 255}, BorderColor: RGBA{56, 189, 248, 235}, BeamColor: "Cyan", IconColor: "Cyan"},
		roleJewel:           {BgColor: RGBA{36, 11, 54, 242}, TextColor: RGBA{244, 114, 182, 255}, BorderColor: RGBA{236, 72, 153, 240}, BeamColor: "Pink", IconColor: "Pink"},
		roleFlaskCharm:      {BgColor: RGBA{22, 20, 32, 225}, TextColor: RGBA{226, 232, 240, 255}, BorderColor: RGBA{100, 116, 139, 205}, BeamColor: "White", IconColor: "White"},
		roleGoldLarge:       {BgColor: RGBA{24, 18, 30, 225}, TextColor: RGBA{233, 213, 161, 255}, BorderColor: RGBA{168, 85, 247, 180}, BeamColor: "Yellow", IconColor: "Yellow"},
		roleGoldSmall:       {BgColor: RGBA{18, 15, 24, 185}, TextColor: RGBA{214, 196, 156, 235}, BorderColor: RGBA{96, 78, 120, 145}},
		roleUniqueHigh:      {BgColor: RGBA{48, 12, 26, 245}, TextColor: RGBA{253, 186, 116, 255}, BorderColor: RGBA{244, 63, 94, 245}, BeamColor: "Red", IconColor: "Red"},
		roleUniqueRegular:   {BgColor: RGBA{34, 12, 24, 235}, TextColor: RGBA{251, 146, 60, 255}, BorderColor: RGBA{190, 24, 93, 220}, BeamColor: "Orange", IconColor: "Orange"},
		roleMechanicBreach:  {BgColor: RGBA{36, 11, 54, 245}, TextColor: RGBA{244, 114, 182, 255}, BorderColor: RGBA{236, 72, 153, 245}, BeamColor: "Pink", IconColor: "Pink"},
		roleMechanicRitual:  {BgColor: RGBA{48, 10, 18, 245}, TextColor: RGBA{252, 165, 165, 255}, BorderColor: RGBA{239, 68, 68, 245}, BeamColor: "Red", IconColor: "Red"},
		roleMechanicAbyss:   {BgColor: RGBA{14, 30, 26, 240}, TextColor: RGBA{94, 242, 200, 255}, BorderColor: RGBA{45, 212, 191, 235}, BeamColor: "Green", IconColor: "Green"},
		roleEconomyHigh:     {BgColor: RGBA{36, 11, 54, 245}, TextColor: RGBA{244, 114, 182, 255}, BorderColor: RGBA{236, 72, 153, 255}, BeamColor: "Pink", IconColor: "Pink"},
		roleEconomyMid:      {BgColor: RGBA{23, 16, 54, 240}, TextColor: RGBA{192, 132, 252, 255}, BorderColor: RGBA{168, 85, 247, 255}, BeamColor: "Purple", IconColor: "Purple"},
		roleEconomyC:        {BgColor: RGBA{22, 20, 32, 225}, TextColor: RGBA{226, 232, 240, 255}, BorderColor: RGBA{100, 116, 139, 220}, BeamColor: "White", IconColor: "White"},
		roleEconomyLow:      {BgColor: RGBA{18, 16, 26, 200}, TextColor: RGBA{182, 176, 202, 240}, BorderColor: RGBA{84, 80, 108, 185}, BeamColor: "Grey", IconColor: "Grey"},
		roleDecoCorrupt:     {BgColor: RGBA{44, 10, 18, 240}, TextColor: RGBA{252, 165, 165, 255}, BorderColor: RGBA{239, 68, 68, 250}},
		roleDecoILvl82:      {BgColor: RGBA{30, 16, 44, 235}, TextColor: RGBA{253, 224, 71, 255}, BorderColor: RGBA{236, 72, 153, 235}},
		roleDecoWaystoneUp:  {BgColor: RGBA{43, 13, 30, 245}, TextColor: RGBA{253, 224, 71, 255}, BorderColor: RGBA{244, 63, 94, 250}},
		roleDecoSalvage:     {BgColor: RGBA{22, 20, 32, 225}, TextColor: RGBA{203, 213, 225, 255}, BorderColor: RGBA{203, 213, 225, 220}},
		roleDecoHighlight:   {BgColor: RGBA{28, 16, 44, 230}, TextColor: RGBA{244, 114, 182, 255}, BorderColor: RGBA{192, 132, 252, 225}},
		roleDecoResetMagic:  {BgColor: RGBA{18, 14, 38, 230}, TextColor: RGBA{167, 139, 250, 255}, BorderColor: RGBA{30, 24, 48, 220}},
		roleDecoResetNormal: {BgColor: RGBA{22, 20, 32, 225}, TextColor: RGBA{203, 213, 225, 255}, BorderColor: RGBA{30, 24, 48, 220}},
		roleHideMuted:       {BgColor: RGBA{15, 14, 20, 175}, TextColor: RGBA{139, 135, 158, 220}, BorderColor: RGBA{68, 64, 88, 155}},
	}
}
