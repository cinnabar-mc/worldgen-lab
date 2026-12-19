package generator

import (
	"maps"
	"reflect"
	"testing"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func dimensionGenerator(t *testing.T, dim world.Dimension) *Generator {
	t.Helper()
	world.DefaultBlockRegistry.Finalize()
	g, err := (Config{Workers: 2, Dimension: dim}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g
}

func generatedColumn(g *Generator, dim world.Dimension, pos world.ChunkPos) *chunk.Column {
	column := &chunk.Column{Chunk: chunk.New(world.DefaultBlockRegistry, dim.Range())}
	g.GenerateColumn(pos, column)
	return column
}

func entityData(column *chunk.Column) []map[string]any {
	data := make([]map[string]any, len(column.Entities))
	for i, e := range column.Entities {
		data[i] = e.Data
	}
	return data
}

func TestDimensionStructuresExportInhabitantsAndLoot(t *testing.T) {
	const chests = "loot_tables/chests/"
	for _, tc := range []struct {
		name   string
		dim    world.Dimension
		chunk  world.ChunkPos
		actors map[string]int
		loot   map[cube.Pos]string
		spawns map[cube.Pos]string
	}{
		{
			name: "fortress spawner", dim: world.Nether, chunk: world.ChunkPos{-18, -14},
			spawns: map[cube.Pos]string{{-282, 70, -223}: "minecraft:blaze"},
		},
		{
			name: "fortress chest", dim: world.Nether, chunk: world.ChunkPos{-19, -14},
			loot: map[cube.Pos]string{{-293, 67, -216}: chests + "nether_bridge.json"},
		},
		{
			name: "bastion rampart", dim: world.Nether, chunk: world.ChunkPos{-115, -13},
			actors: map[string]int{"minecraft:piglin_brute": 3, "minecraft:piglin": 2},
			loot:   map[cube.Pos]string{{-1836, 82, -203}: chests + "bastion_other.json", {-1835, 82, -203}: chests + "bastion_other.json"},
		},
		{
			name: "bastion treasure", dim: world.Nether, chunk: world.ChunkPos{-114, -10},
			actors: map[string]int{"minecraft:piglin_brute": 3},
			loot:   map[cube.Pos]string{{-1823, 36, -155}: chests + "bastion_treasure.json", {-1821, 36, -155}: chests + "bastion_treasure.json"},
			spawns: map[cube.Pos]string{{-1822, 39, -150}: "minecraft:magma_cube"},
		},
		{
			name: "bastion hoglin stable", dim: world.Nether, chunk: world.ChunkPos{-113, -53},
			actors: map[string]int{"minecraft:piglin_brute": 2, "minecraft:piglin": 2, "minecraft:hoglin": 2},
		},
		{
			name: "End city ship", dim: world.End, chunk: world.ChunkPos{103, -90},
			actors: map[string]int{"minecraft:shulker": 1},
			loot:   map[cube.Pos]string{{1649, 133, -1429}: chests + "end_city_treasure.json", {1651, 133, -1429}: chests + "end_city_treasure.json"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := dimensionGenerator(t, tc.dim)
			column := generatedColumn(g, tc.dim, tc.chunk)
			actors := map[string]int{}
			for _, e := range column.Entities {
				actors[e.Data["identifier"].(string)]++
			}
			if !maps.Equal(actors, tc.actors) {
				t.Errorf("actors = %v, want %v", actors, tc.actors)
			}
			loot, spawns := map[cube.Pos]string{}, map[cube.Pos]string{}
			for _, b := range column.BlockEntities {
				if table, ok := b.Data["LootTable"].(string); ok {
					loot[b.Pos] = table
				}
				if id, ok := b.Data["EntityIdentifier"].(string); ok {
					spawns[b.Pos] = id
				}
			}
			for pos, want := range tc.loot {
				if loot[pos] != want {
					t.Errorf("loot at %v = %q, want %q", pos, loot[pos], want)
				}
			}
			if !maps.Equal(spawns, tc.spawns) {
				t.Errorf("spawners = %v, want %v", spawns, tc.spawns)
			}

			again := generatedColumn(dimensionGenerator(t, tc.dim), tc.dim, tc.chunk)
			if chunkHash(again.Chunk) != chunkHash(column.Chunk) || !reflect.DeepEqual(entityData(again), entityData(column)) || !reflect.DeepEqual(again.BlockEntities, column.BlockEntities) {
				t.Error("a second generator made a different column")
			}
		})
	}
}

func TestEndShipsCarryElytra(t *testing.T) {
	g := dimensionGenerator(t, world.End)
	for pos, face := range map[cube.Pos]cube.Face{
		{1650, 134, -1429}: cube.FaceSouth,
		{2078, 93, 713}:    cube.FaceEast,
		{3117, 126, -569}:  cube.FaceWest,
	} {
		cp := world.ChunkPos{int32(pos.X() >> 4), int32(pos.Z() >> 4)}
		column := generatedColumn(g, world.End, cp)
		b, _ := world.DefaultBlockRegistry.BlockByRuntimeID(column.Chunk.Block(uint8(pos.X()&15), int16(pos.Y()), uint8(pos.Z()&15), 0))
		if frame, ok := b.(block.ItemFrame); !ok || frame.Facing != face {
			t.Errorf("block at %v = %#v, want an item frame on the %v face", pos, b, face)
		}
		elytra := false
		for _, e := range column.BlockEntities {
			if it, ok := e.Data["Item"].(map[string]any); ok && e.Pos == pos {
				elytra = it["Name"] == "minecraft:elytra" && it["Count"] == byte(1)
			}
		}
		if !elytra {
			t.Errorf("item frame at %v has no elytra", pos)
		}
		guard := pos.Side(face.Opposite()).Side(cube.FaceDown)
		guarded := false
		for _, e := range column.Entities {
			if p, ok := e.Data["Pos"].([]float32); ok && e.Data["identifier"] == "minecraft:shulker" {
				guarded = guarded || p[0] == float32(guard.X())+.5 && p[1] == float32(guard.Y()) && p[2] == float32(guard.Z())+.5
			}
		}
		if !guarded {
			t.Errorf("no shulker guards the elytra at %v", pos)
		}
	}
}
