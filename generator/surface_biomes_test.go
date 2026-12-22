package generator

import (
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func TestSurfaceBiomes(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	monument, ok, err := g.LocateStructure("monument", 0, 0, 100, nil)
	if err != nil || !ok {
		t.Fatalf("monument = %v, %v", ok, err)
	}
	world.DefaultBlockRegistry.Finalize()
	for _, pos := range []world.ChunkPos{{0, 0}, {-7, 12}, {int32(monument[0] >> 4), int32(monument[2] >> 4)}} {
		c := chunk.New(world.DefaultBlockRegistry, world.Overworld.Range())
		if err := g.Generate(t.Context(), pos, c); err != nil {
			t.Fatal(err)
		}
		biomes, err := g.SurfaceBiomes(int(pos[0])*16, int(pos[1])*16, 4, 4, 4)
		if err != nil || len(biomes) != 16 {
			t.Fatalf("%v biomes, %v", len(biomes), err)
		}
		for i, b := range biomes {
			if want := c.Biome(uint8(i%4*4), 64, uint8(i/4*4)); b.EncodeBiome() != int(want) {
				t.Errorf("chunk %v place %v: %v, want biome %v", pos, i, b, want)
			}
		}
	}
	around, err := g.SurfaceBiomes(monument[0], monument[2], 1, 1, 1)
	if err != nil || around[0].Depth() >= -1 {
		t.Fatalf("biome of a monument = %v, %v", around, err)
	}
	if _, err := g.SurfaceBiomes(0, 0, 0, 1, 1); err == nil {
		t.Fatal("a step of 0 succeeded")
	}
}

func BenchmarkSurfaceBiomes(b *testing.B) {
	g, err := (Config{Workers: 2}).New(b.Context(), 42, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer g.Close()
	for b.Loop() {
		if _, err := g.SurfaceBiomes(-260, -260, 4, 130, 130); err != nil {
			b.Fatal(err)
		}
	}
}
