package generator

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

func TestLocateStructure(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for _, structure := range []string{"monument", "village_plains", "buried_treasure", "trial_chambers"} {
		found, ok, err := g.LocateStructure(structure, 0, 0, 100, nil)
		if err != nil || !ok {
			t.Fatalf("%v: %v, %v", structure, ok, err)
		}
		pieces, err := g.StructurePieces(structure, world.ChunkPos{int32(found[0] >> 4), int32(found[2] >> 4)})
		if err != nil || len(pieces) == 0 {
			t.Fatalf("%v at %v has no pieces: %v", structure, found, err)
		}
		next, ok, err := g.LocateStructure(structure, 0, 0, 100, []cube.Pos{found})
		if err != nil || !ok || next == found {
			t.Fatalf("%v after skipping %v = %v, %v, %v", structure, found, next, ok, err)
		}
		t.Logf("%v at %v, then %v", structure, found, next)
	}
	if _, ok, err := g.LocateStructure("fortress", 0, 0, 10, nil); ok || err != nil {
		t.Fatalf("fortress in the overworld = %v, %v", ok, err)
	}
}

func TestLocateSnowyVillage(t *testing.T) {
	g := dimensionGenerator(t, world.Overworld)
	pos, ok, err := g.LocateStructureContext(t.Context(), "village_snowy", 0, 0, 100, nil)
	if err != nil || !ok || pos != (cube.Pos{5824, 0, -464}) {
		t.Fatalf("snowy village = %v, %v, %v", pos, ok, err)
	}
}
