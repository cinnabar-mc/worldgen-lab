package generator

import (
	"fmt"
	"maps"
	"reflect"
	"sync"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
)

var spawningStructureNames = []string{"fortress", "monument", "swamp_hut", "pillager_outpost", "ancient_city"}

const largeNegativeStructureSeed = -7046029254386353131

func TestStructurePiecesRegionParity(t *testing.T) {
	for _, seed := range []int64{42, largeNegativeStructureSeed, 12345} {
		for _, dim := range []world.Dimension{world.Overworld, world.Nether, world.End} {
			t.Run(fmt.Sprintf("%d/%v", seed, dim), func(t *testing.T) {
				g, err := (Config{Dimension: dim, Workers: 4}).New(t.Context(), seed, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer g.Close()

				names := append([]string{}, spawningStructureNames...)
				var kind string
				var origin world.ChunkPos
				switch dim {
				case world.Overworld:
					kind, origin = "monument", world.ChunkPos{45, -18}
				case world.Nether:
					kind, origin = "fortress", world.ChunkPos{0, 0}
				case world.End:
					names = append(names, "end_city")
					kind, origin = "end_city", world.ChunkPos{65, -35}
				}
				locate, found, err := g.LocateStructure(kind, int(origin[0])*16, int(origin[1])*16, 48, nil)
				if err != nil || !found {
					t.Fatalf("locate %s: %v, %v", kind, found, err)
				}
				x, z := int32(locate[0]>>4), int32(locate[2]>>4)
				cropped := [][2]world.ChunkPos{
					{{x - 16, z - 16}, {x - 1, z + 15}},
					{{x + 1, z - 16}, {x + 16, z + 15}},
					{{x - 1, z - 16}, {x + 1, z - 1}},
					{{x - 1, z + 1}, {x + 1, z + 16}},
				}
				regions := append([][2]world.ChunkPos{{{-16, -16}, {15, 15}}}, cropped...)
				if dim == world.Overworld {
					city, found, err := g.LocateStructure("ancient_city", 816, -752, 48, nil)
					if err != nil || !found {
						t.Fatalf("locate ancient city: %v, %v", found, err)
					}
					cx, cz := int32(city[0]>>4), int32(city[2]>>4)
					pieces, err := g.StructurePieces("ancient_city", world.ChunkPos{cx, cz})
					if err != nil || len(pieces) == 0 {
						t.Fatalf("ancient city at %v has %d pieces, error %v", city, len(pieces), err)
					}
					regions = append(regions, [2]world.ChunkPos{{cx - 16, cz - 16}, {cx + 15, cz + 15}})
				}
				if dim == world.Overworld && seed == 42 {
					regions = append(regions,
						[2]world.ChunkPos{{-32, 16}, {-1, 47}},
						[2]world.ChunkPos{{64, 128}, {95, 159}},
					)
				}
				sawBorder := false
				for _, region := range regions {
					sawBorder = compareStructureRegion(t, g, names, region[0], region[1]) || sawBorder
				}
				if !sawBorder {
					t.Fatalf("no start outside any sampled rectangle contributed a piece near %s at %v", kind, locate)
				}
			})
		}
	}
}

func compareStructureRegion(t *testing.T, g *Generator, names []string, regionMin, regionMax world.ChunkPos) bool {
	t.Helper()
	starts, err := g.StructurePiecesRegion(names, regionMin, regionMax)
	if err != nil {
		t.Fatal(err)
	}
	type chunkName struct {
		pos  world.ChunkPos
		name int
	}
	byChunk := map[chunkName]map[Piece]int{}
	sawBorder := false
	seen := map[chunkName]bool{}
	for _, s := range starts {
		key := chunkName{s.Chunk, s.NameIndex}
		if seen[key] {
			t.Fatalf("duplicate start for %s at %v", names[s.NameIndex], s.Chunk)
		}
		seen[key] = true
		for _, p := range s.Pieces {
			loX := max(s.MinChunk[0], int32(p.Min[0]>>4))
			loZ := max(s.MinChunk[1], int32(p.Min[2]>>4))
			hiX := min(s.MaxChunk[0], int32(p.Max[0]>>4))
			hiZ := min(s.MaxChunk[1], int32(p.Max[2]>>4))
			if loX < regionMin[0] || loZ < regionMin[1] || hiX > regionMax[0] || hiZ > regionMax[1] || loX > hiX || loZ > hiZ {
				t.Fatalf("piece has invalid chunk bounds: %v, %+v", p, s)
			}
			sawBorder = sawBorder || s.Chunk[0] < regionMin[0] || s.Chunk[0] > regionMax[0] || s.Chunk[1] < regionMin[1] || s.Chunk[1] > regionMax[1]
			for x := loX; x <= hiX; x++ {
				for z := loZ; z <= hiZ; z++ {
					key := chunkName{world.ChunkPos{x, z}, s.NameIndex}
					if byChunk[key] == nil {
						byChunk[key] = make(map[Piece]int)
					}
					byChunk[key][p]++
				}
			}
		}
	}
	for x := regionMin[0]; x <= regionMax[0]; x++ {
		for z := regionMin[1]; z <= regionMax[1]; z++ {
			pos := world.ChunkPos{x, z}
			for i, name := range names {
				pieces, err := g.StructurePieces(name, pos)
				if err != nil {
					t.Fatal(err)
				}
				want := map[Piece]int{}
				for _, p := range pieces {
					want[p]++
				}
				if got := byChunk[chunkName{pos, i}]; !maps.Equal(got, want) {
					t.Fatalf("region %v to %v, %s at %v: got %v, want %v", regionMin, regionMax, name, pos, got, want)
				}
			}
		}
	}
	t.Logf("%v to %v: %d chunks × %d names, %d starts, external start %t", regionMin, regionMax,
		(regionMax[0]-regionMin[0]+1)*(regionMax[1]-regionMin[1]+1), len(names), len(starts), sawBorder)
	return sawBorder
}

func TestStructurePiecesRegionConcurrentClose(t *testing.T) {
	config := Config{Dimension: world.Nether, Workers: 4}
	g, err := config.New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	sibling, err := config.New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sibling.Close()
	min, max := world.ChunkPos{-16, -16}, world.ChunkPos{15, 15}
	want, err := g.StructurePiecesRegion(spawningStructureNames, min, max)
	if err != nil || len(want) == 0 {
		t.Fatalf("baseline starts %d, error %v", len(want), err)
	}
	var ready, callers sync.WaitGroup
	ready.Add(8)
	for range 8 {
		callers.Go(func() {
			first, err := g.StructurePiecesRegion(spawningStructureNames, min, max)
			ready.Done()
			if err != nil || !reflect.DeepEqual(want, first) {
				t.Errorf("concurrent first lookup: starts %d, error %v", len(first), err)
			}
			for range 16 {
				got, err := g.StructurePiecesRegion(spawningStructureNames, min, max)
				if err != nil && err.Error() == "Steel generator is closed" {
					return
				}
				if err != nil || !reflect.DeepEqual(want, got) {
					t.Errorf("concurrent lookup: starts %d, error %v", len(got), err)
					return
				}
			}
		})
	}
	ready.Wait()
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	callers.Wait()
	if _, err := g.StructurePiecesRegion(spawningStructureNames, min, max); err == nil {
		t.Error("lookup succeeded after Close")
	}
	if got, err := sibling.StructurePiecesRegion(spawningStructureNames, min, max); err != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("other handle after Close: starts %d, error %v", len(got), err)
	}
}

func TestStructurePiecesRegionInput(t *testing.T) {
	g, err := (Config{Workers: 4}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for _, tc := range []struct {
		names []string
		min   world.ChunkPos
		max   world.ChunkPos
	}{
		{names: []string{""}},
		{names: []string{"\xff"}},
		{names: []string{"monument"}, max: world.ChunkPos{64, 0}},
		{names: []string{"monument"}, min: world.ChunkPos{0, 1}},
		{names: []string{"monument"}, min: world.ChunkPos{-1_800_001, 0}, max: world.ChunkPos{-1_800_001, 0}},
		{names: make([]string, 65)},
	} {
		if _, err := g.StructurePiecesRegion(tc.names, tc.min, tc.max); err == nil {
			t.Errorf("accepted invalid input %+v", tc)
		}
	}
	pos := world.ChunkPos{104, -116}
	for _, names := range [][]string{nil, {"unknown_structure", "stronghold"}} {
		if starts, err := g.StructurePiecesRegion(names, pos, pos); err != nil || len(starts) != 0 {
			t.Errorf("empty lookup %v: starts %d, error %v", names, len(starts), err)
		}
	}
	starts, err := g.StructurePiecesRegion([]string{"unknown_structure", "monument", "monument"}, pos, pos)
	if err != nil || len(starts) != 2 || starts[0].NameIndex != 1 || starts[1].NameIndex != 2 ||
		!reflect.DeepEqual(starts[0].Pieces, starts[1].Pieces) {
		t.Fatalf("repeated names: starts %+v, error %v", starts, err)
	}
}

func TestStructurePiecesRegionDensePlacements(t *testing.T) {
	g, err := (Config{Workers: 4}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	compareStructureRegion(t, g, []string{"buried_treasure", "mineshaft"}, world.ChunkPos{-102, -11}, world.ChunkPos{-93, -2})
}
