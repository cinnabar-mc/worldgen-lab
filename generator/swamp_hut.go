package generator

import (
	"math/rand/v2"

	"github.com/df-mc/dragonfly/server/block/cube"
)

// brewMarker is the Java state that the patched swamp hut has in place of its cauldron.
const brewMarker = "minecraft:powder_snow_cauldron[level=1]"

// brews holds the IDs of the potions in swamp hut cauldrons, each up to a roll out of 100.
var brews = []struct {
	below int
	id    int16
}{
	{10, 19},  // Water Breathing
	{15, 12},  // Fire Resistance
	{30, 14},  // Swiftness
	{40, 17},  // Slowness
	{65, 25},  // Poison
	{75, 34},  // Weakness
	{100, 21}, // Healing
}

// learnBrewLevels finds the runtime IDs of cauldrons with one to three bottles.
func (t *translator) learnBrewLevels() {
	name, props, ok := t.state("minecraft:water_cauldron[level=1]")
	if !ok {
		return
	}
	var levels [3]uint32
	for i := range levels {
		props["fill_level"] = int32(i*2 + 2)
		if levels[i], ok = t.registry.StateToRuntimeID(name, props); !ok {
			return
		}
	}
	t.brewLevels, t.brewing = levels, true
}

// brew returns the cauldron of the swamp hut at a position, which only depends on that position.
func (t *translator) brew(at cube.Pos) (uint32, map[string]any) {
	r := rand.New(rand.NewPCG(uint64(at[0]), uint64(at[2])))
	level, roll := t.brewLevels[r.IntN(len(t.brewLevels))], r.IntN(100)
	for _, b := range brews {
		if roll < b.below {
			return level, map[string]any{"id": "Cauldron", "PotionId": b.id, "PotionType": int16(0)}
		}
	}
	panic("unreachable")
}
