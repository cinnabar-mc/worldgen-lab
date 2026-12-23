package generator

import (
	"math"
	"strings"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func TestGeneratedStructuresExportInhabitantsAndLoot(t *testing.T) {
	world.DefaultBlockRegistry.Finalize()
	for _, tc := range []struct {
		name     string
		seed     int64
		from, to world.ChunkPos
		surface  bool
		want     []string
	}{
		{"monument", 13579, world.ChunkPos{102, -118}, world.ChunkPos{109, -111}, false, []string{
			"minecraft:elder_guardian", "minecraft:elder_guardian", "minecraft:elder_guardian",
			"loot_tables/entities/cold_ocean_ruins_brushable_block.json",
		}},
		{"swamp hut", 42, world.ChunkPos{-17, 22}, world.ChunkPos{-17, 22}, true, []string{"minecraft:cat", "minecraft:witch"}},
		{"village", 42, world.ChunkPos{38, -21}, world.ChunkPos{42, -16}, true, []string{
			"minecraft:villager_v2", "minecraft:villager_v2", "minecraft:villager_v2", "minecraft:villager_v2",
			"minecraft:iron_golem", "minecraft:cat", "minecraft:cow", "minecraft:sheep",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, err := (Config{Workers: 4}).New(t.Context(), tc.seed, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer g.Close()
			found := map[string]int{}
			actorsWithSurface := map[string]int{}
			for x := tc.from[0]; x <= tc.to[0]; x++ {
				for z := tc.from[1]; z <= tc.to[1]; z++ {
					column := &chunk.Column{Chunk: testChunk()}
					g.GenerateColumn(world.ChunkPos{x, z}, column)
					for _, e := range column.Entities {
						name := e.Data["identifier"].(string)
						found[name]++
						if e.Data["Surface"] == byte(1) {
							actorsWithSurface[name]++
						}
					}
					for _, e := range column.BlockEntities {
						if table, ok := e.Data["LootTable"].(string); ok {
							found[table]++
						}
					}
				}
			}
			t.Log(found)
			for _, name := range tc.want {
				if !strings.HasPrefix(name, "minecraft:") {
					continue
				}
				wantSurface := 0
				if tc.surface {
					wantSurface = found[name]
				}
				if got := actorsWithSurface[name]; got != wantSurface {
					t.Errorf("%s: %d surface actors, want %d", name, got, wantSurface)
				}
			}
			for _, want := range tc.want {
				if found[want]--; found[want] < 0 {
					t.Errorf("missing %s", want)
				}
			}
		})
	}
}

func TestGeneratedOutpostHasGarrison(t *testing.T) {
	g := dimensionGenerator(t, world.Overworld)
	pillagers, captains := 0, 0
	for _, pos := range []world.ChunkPos{{78, 143}, {78, 144}} {
		column := generatedColumn(g, world.Overworld, pos)
		for _, e := range column.Entities {
			if e.Data["identifier"] != "minecraft:pillager" {
				continue
			}
			pillagers++
			if e.Data["Variant"] == int32(1) {
				captains++
			}
			if e.Data["Surface"] != byte(0) {
				t.Errorf("outpost pillager has Surface=%v, want byte(0) for the structure respawn cap", e.Data["Surface"])
			}
			at := e.Data["Pos"].([]float32)
			x, y, z := math.Floor(float64(at[0])), math.Floor(float64(at[1])), math.Floor(float64(at[2]))
			if float64(at[0]) != x+0.5 || float64(at[2]) != z+0.5 || float64(at[1]) != y {
				t.Errorf("outpost pillager at %v is not centered on its floor block", at)
			}
			for dy := range 2 {
				if id := column.Chunk.Block(uint8(int(x)&15), int16(y)+int16(dy), uint8(int(z)&15), 0); id != world.DefaultBlockRegistry.AirRuntimeID() {
					b, _ := world.DefaultBlockRegistry.BlockByRuntimeID(id)
					name, _ := b.EncodeBlock()
					t.Errorf("outpost pillager at %v overlaps %s at Y=%d", at, name, int(y)+dy)
				}
			}
		}
	}
	if pillagers != 8 || captains != 1 {
		t.Errorf("generated %d pillagers and %d captains, want eight pillagers including one captain", pillagers, captains)
	}
}
