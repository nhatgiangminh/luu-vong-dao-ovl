package item

import "testing"

func TestSmartSelectMods_AdvancedTieredAndFractured(t *testing.T) {
	mods := []Modifier{
		{ID: "imp-1", Kind: ModImplicit, Text: "+15 to Maximum Life"},
		{ID: "mod-1", Kind: ModExplicit, Affix: AffixPrefix, Tier: 1, Text: "35% increased Movement Speed"},
		{ID: "mod-2", Kind: ModExplicit, Affix: AffixPrefix, Tier: 2, Text: "+88 to Maximum Life"},
		{ID: "mod-3", Kind: ModFractured, Affix: AffixSuffix, Tier: 2, Text: "+42% to Lightning Resistance"},
		{ID: "mod-4", Kind: ModExplicit, Affix: AffixSuffix, Tier: 1, Text: "15% increased Light Radius"},
		{ID: "mod-5", Kind: ModExplicit, Affix: AffixSuffix, Tier: 4, Text: "+12 to Accuracy Rating"},
		{ID: "mod-6", Kind: ModExplicit, Affix: AffixSuffix, Tier: 2, Text: "+28% to Chaos Resistance"},
		{ID: "rune-1", Kind: ModSocketed, Text: "+12% to Fire Resistance"},
	}

	got := SmartSelectMods(mods, "Boots", GearGroupArmour)

	wantSelected := []string{"mod-1", "mod-2", "mod-3", "mod-6"}
	if len(got) != len(wantSelected) {
		t.Fatalf("selected %d mods (%v), want %d (%v)", len(got), got, len(wantSelected), wantSelected)
	}
	for _, id := range wantSelected {
		if !got[id] {
			t.Errorf("expected %s to be selected, got %v", id, got)
		}
	}
	for _, excluded := range []string{"imp-1", "mod-4", "mod-5", "rune-1"} {
		if got[excluded] {
			t.Errorf("expected %s to be excluded, got %v", excluded, got)
		}
	}
}

func TestSmartSelectMods_CapsAtFourForSixHighTierMods(t *testing.T) {
	mods := []Modifier{
		{ID: "m1", Kind: ModExplicit, Tier: 1, Text: "+95 to Maximum Life"},
		{ID: "m2", Kind: ModExplicit, Tier: 1, Text: "+45% to Fire Resistance"},
		{ID: "m3", Kind: ModExplicit, Tier: 1, Text: "+45% to Cold Resistance"},
		{ID: "m4", Kind: ModExplicit, Tier: 1, Text: "+45% to Lightning Resistance"},
		{ID: "m5", Kind: ModExplicit, Tier: 1, Text: "+30% to Chaos Resistance"},
		{ID: "m6", Kind: ModFractured, Tier: 1, Text: "+2 to Level of all Minion Skills"},
	}

	got := SmartSelectMods(mods, "Amulets", GearGroupJewellery)
	if len(got) != 4 {
		t.Fatalf("expected cap of 4 mods, got %d (%v)", len(got), got)
	}
	// Fractured +2 Skill Levels and T1 Chaos Resistance must be among the top 4.
	if !got["m6"] {
		t.Errorf("expected Fractured +2 Skill Levels (m6) to be selected")
	}
	if !got["m5"] {
		t.Errorf("expected T1 Chaos Resistance (m5) to be selected")
	}
}

func TestSmartSelectMods_PlainCtrlCFallbackCapsAtThreeMetaStats(t *testing.T) {
	// Plain Ctrl+C snapshot has Tier == 0 on all modifiers.
	mods := []Modifier{
		{ID: "p1", Kind: ModExplicit, Text: "+85 to Maximum Life"},
		{ID: "p2", Kind: ModExplicit, Text: "+38% to Fire Resistance"},
		{ID: "p3", Kind: ModExplicit, Text: "+36% to Cold Resistance"},
		{ID: "p4", Kind: ModExplicit, Text: "+29% to Chaos Resistance"},
		{ID: "p5", Kind: ModExplicit, Text: "15% increased Light Radius"},
		{ID: "p6", Kind: ModSocketed, Text: "+12% to Lightning Resistance"},
	}

	got := SmartSelectMods(mods, "Rings", GearGroupJewellery)
	if len(got) != 3 {
		t.Fatalf("expected plain Ctrl+C fallback cap of 3 mods, got %d (%v)", len(got), got)
	}
	if !got["p4"] || !got["p1"] {
		t.Errorf("expected Chaos Res (p4) and Maximum Life (p1) among top 3, got %v", got)
	}
	if got["p5"] || got["p6"] {
		t.Errorf("expected junk (p5) and socketed rune (p6) to be excluded, got %v", got)
	}
}

func TestSmartSelectMods_SkipsJunkOnlyItem(t *testing.T) {
	mods := []Modifier{
		{ID: "j1", Kind: ModExplicit, Tier: 5, Text: "10% increased Light Radius"},
		{ID: "j2", Kind: ModExplicit, Tier: 6, Text: "Reflects 8 Physical Damage to Attackers (Thorns)"},
	}

	got := SmartSelectMods(mods, "Helmets", GearGroupArmour)
	if len(got) != 0 {
		t.Fatalf("expected 0 mods selected on low-tier junk item, got %v", got)
	}
}

func TestSmartSelectMods_ExcludesT1JunkHybridAccuracyAndLowTierFiller(t *testing.T) {
	// Fewer than 4 good mods: T1 Light Radius, T1 hybrid Accuracy half, T1 flat Life Regen,
	// and T6/T7 filler must NOT be picked.
	mods := []Modifier{
		{ID: "phys", Kind: ModExplicit, Tier: 1, IsHybrid: true, Text: "75% increased Physical Damage"},
		{ID: "acc", Kind: ModExplicit, Tier: 1, IsHybrid: true, Text: "+180 to Accuracy Rating"},
		{ID: "light", Kind: ModExplicit, Tier: 1, Text: "20% increased Light Radius"},
		{ID: "regen", Kind: ModExplicit, Tier: 1, Text: "Regenerate 18.5 Life per second"},
		{ID: "t6life", Kind: ModExplicit, Tier: 6, Text: "+15 to Maximum Life"},
		{ID: "t7res", Kind: ModExplicit, Tier: 7, Text: "+9% to Fire Resistance"},
		{ID: "t6ms", Kind: ModExplicit, Tier: 6, Text: "10% increased Movement Speed"},
	}

	got := SmartSelectMods(mods, "Boots", GearGroupArmour)
	if len(got) != 1 || !got["phys"] {
		t.Fatalf("expected only hybrid Physical Damage to be selected, got %v", got)
	}
}

func TestSmartSelectMods_IgnoresNegativeRollsAndWaystoneMonsterDebuffs(t *testing.T) {
	negRes := -12.0
	negMS := 10.0
	mods := []Modifier{
		{ID: "w1", Kind: ModExplicit, Text: "Players have -12% to all Elemental Resistances", Value: &negRes},
		{ID: "w2", Kind: ModExplicit, Text: "Monsters deal 25% increased Physical Damage"},
		{ID: "w3", Kind: ModExplicit, Text: "Monsters have +40% to Fire Resistance"},
		{ID: "w4", Kind: ModExplicit, Text: "Monsters gain 30% of Damage as Extra Fire Damage"},
		{ID: "w5", Kind: ModExplicit, Text: "10% reduced Movement Speed", Value: &negMS},
		{ID: "w6", Kind: ModExplicit, Text: "80% increased Rarity of Items found in this Area"},
	}

	got := SmartSelectMods(mods, "Waystones", GearGroupWaystone)
	if len(got) != 1 || !got["w6"] {
		t.Fatalf("expected only positive Rarity mod (w6) selected on Waystone, got %v", got)
	}
}

func TestSmartSelectMods_DeterministicStrictWeakOrderingAcrossMixedTiersAndFociBonus(t *testing.T) {
	// Scores tie at 80:
	// - idx 0: Fractured T3 Strength (10 + 50 + 8 + 12 = 80)
	// - idx 1: Untiered Fractured Max Life (10 + 50 + 0 + 20 = 80)
	// - idx 2: Explicit T1 +Skill Levels (10 + 40 + 30 = 80)
	// With strict weak ordering (tierRank: T1 < T3 < untiered), all 3 stay deterministic,
	// and when capped at 4 alongside two higher mods, T1 & T3 win over untiered consistently.
	mods := []Modifier{
		{ID: "frac-t3", Kind: ModFractured, Tier: 3, Text: "+30 to Strength"},
		{ID: "frac-untiered", Kind: ModFractured, Tier: 0, Text: "+80 to Maximum Life"},
		{ID: "exp-t1", Kind: ModExplicit, Tier: 1, Text: "+2 to Level of all Spell Skills"},
		{ID: "foci-extra", Kind: ModExplicit, Tier: 1, Text: "Gain 15% of Damage as Extra Cold Damage"},
		{ID: "foci-es", Kind: ModExplicit, Tier: 1, Text: "+120 to Maximum Energy Shield"},
		{ID: "foci-spell", Kind: ModExplicit, Tier: 1, Text: "90% increased Spell Damage"},
	}

	got := SmartSelectMods(mods, "Foci", GearGroupArmour)
	if len(got) != 4 {
		t.Fatalf("expected 4 mods selected, got %d (%v)", len(got), got)
	}
	// Foci offense bonus gives foci-extra 10+40+24=74; wait: top 4 by score:
	// frac-t3(80, T3), frac-untiered(80, untiered), exp-t1(80, T1) -> all 3 at 80,
	// plus foci-extra(74) beats foci-es(70) and foci-spell(70) ONLY because "Foci" gets the +24 offense bonus!
	if !got["foci-extra"] {
		t.Fatalf("expected Foci offense bonus to push foci-extra (74) ahead of ES/Spell (70), got %v", got)
	}
	if !got["exp-t1"] || !got["frac-t3"] || !got["frac-untiered"] {
		t.Fatalf("expected all 80-point mods selected deterministically, got %v", got)
	}

	// Verify strict weak ordering at the 4-mod cap: two 90-point mods leave only 2 slots
	// for the three 80-point ties, so T1 (exp-t1) and T3 (frac-t3) must beat untiered (tier 0).
	tiedBoundary := []Modifier{
		{ID: "top-1", Kind: ModFractured, Tier: 1, Text: "+2 to Level of all Minion Skills"},
		{ID: "top-2", Kind: ModFractured, Tier: 1, Text: "+35% to Chaos Resistance"},
		{ID: "frac-untiered", Kind: ModFractured, Tier: 0, Text: "+80 to Maximum Life"},
		{ID: "frac-t3", Kind: ModFractured, Tier: 3, Text: "+30 to Strength"},
		{ID: "exp-t1", Kind: ModExplicit, Tier: 1, Text: "+2 to Level of all Spell Skills"},
	}
	gotTie := SmartSelectMods(tiedBoundary, "Amulets", GearGroupJewellery)
	if len(gotTie) != 4 || !gotTie["exp-t1"] || !gotTie["frac-t3"] || gotTie["frac-untiered"] {
		t.Fatalf("expected tiered T1 & T3 ties to beat untiered tie at cap, got %v", gotTie)
	}
}
