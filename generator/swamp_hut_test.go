package generator

import (
	"maps"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func TestSwampHutBrews(t *testing.T) {
	tr := conversionTranslator(t)
	potions, levels := map[int16]float64{}, map[uint32]float64{}
	const huts = 20000
	for i := range huts {
		at := cube.Pos{i * 37, 66, i * -91}
		level, data := tr.brew(at)
		if again, same := tr.brew(at); again != level || !maps.Equal(data, same) {
			t.Fatalf("the brew at %v changed", at)
		}
		levels[level] += 1. / huts
		potions[data["PotionId"].(int16)] += 1. / huts
	}
	for id, want := range map[int16]float64{19: .1, 12: .05, 14: .15, 17: .1, 25: .25, 34: .1, 21: .25} {
		if got := potions[id]; got < want-.015 || got > want+.015 {
			t.Errorf("share of potion %v = %v, want %v", id, got, want)
		}
	}
	for i, id := range tr.brewLevels {
		name, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(id)
		if name != "minecraft:cauldron" || props["cauldron_liquid"] != "water" || props["fill_level"] != int32(i*2+2) {
			t.Errorf("cauldron with %v bottles is %v %v", i+1, name, props)
		}
		if share := levels[id]; share < .31 || share > .36 {
			t.Errorf("share of %v bottles = %v, want a third", i+1, share)
		}
	}
}

func TestGeneratedSwampHutHasBrew(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	hut, ok, err := g.LocateStructure("swamp_hut", 0, 0, 100, nil)
	if err != nil || !ok {
		t.Fatalf("swamp hut = %v, %v", ok, err)
	}
	brewing := 0
	for x := hut[0]>>4 - 1; x <= hut[0]>>4+1; x++ {
		for z := hut[2]>>4 - 1; z <= hut[2]>>4+1; z++ {
			column := &chunk.Column{Chunk: testChunk()}
			g.GenerateColumn(world.ChunkPos{int32(x), int32(z)}, column)
			for _, e := range column.BlockEntities {
				if e.Data["id"] != "Cauldron" {
					continue
				}
				brewing++
				id := column.Chunk.Block(uint8(e.Pos[0]&15), int16(e.Pos[1]), uint8(e.Pos[2]&15), 0)
				if name, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(id); name != "minecraft:cauldron" || props["cauldron_liquid"] != "water" || props["fill_level"] == int32(0) {
					t.Errorf("the brew at %v is in %v %v", e.Pos, name, props)
				}
			}
		}
	}
	if brewing != 1 {
		t.Errorf("found %v brews around the swamp hut at %v, want 1", brewing, hut)
	}
}

func TestIglooVillagersHaveRandomProfessions(t *testing.T) {
	convert := func(profession, biome string) (int32, int32) {
		bedrock := map[string]any{}
		convertVillager(map[string]any{"VillagerData": map[string]any{"profession": profession, "type": biome}}, bedrock)
		return bedrock["Variant"].(int32), bedrock["MarkVariant"].(int32)
	}
	seen := map[int32]bool{}
	for range 2000 {
		profession, biome := convert("minecraft:cleric", "minecraft:plains")
		if biome != 4 {
			t.Fatalf("igloo villager has biome %v, want snow", biome)
		}
		seen[profession] = true
	}
	if len(seen) != 14 || seen[0] {
		t.Errorf("igloo villagers have professions %v, want 1 to 14", seen)
	}
	if profession, biome := convert("minecraft:nitwit", "minecraft:desert"); profession != 14 || biome != 1 {
		t.Errorf("village nitwit became %v of biome %v", profession, biome)
	}
}
