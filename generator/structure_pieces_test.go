package generator

import (
	"slices"
	"strings"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

func TestGeneratedStructureMaterials(t *testing.T) {
	g := dimensionGenerator(t, world.Overworld)
	for _, structure := range []string{"igloo", "shipwreck"} {
		t.Run(structure, func(t *testing.T) {
			start, ok, err := g.LocateStructure(structure, 0, 0, 100, nil)
			if err != nil || !ok {
				t.Fatalf("locate %s: %v, %v", structure, ok, err)
			}
			packedIce, strippedLogs, lootChests := 0, 0, 0
			for cx := start.X()>>4 - 2; cx <= start.X()>>4+2; cx++ {
				for cz := start.Z()>>4 - 2; cz <= start.Z()>>4+2; cz++ {
					pos := world.ChunkPos{int32(cx), int32(cz)}
					pieces, err := g.StructurePieces(structure, pos)
					if err != nil {
						t.Fatal(err)
					}
					if len(pieces) == 0 {
						continue
					}
					column := generatedColumn(g, world.Overworld, pos)
					for _, e := range column.BlockEntities {
						table, _ := e.Data["LootTable"].(string)
						if strings.HasPrefix(table, "loot_tables/chests/shipwreck") {
							lootChests++
						}
					}
					c := column.Chunk
					for z := cz * 16; z < cz*16+16; z++ {
						for x := cx * 16; x < cx*16+16; x++ {
							if !slices.ContainsFunc(pieces, func(p Piece) bool {
								return p.Min.X() <= x && x <= p.Max.X() && p.Min.Z() <= z && z <= p.Max.Z()
							}) {
								continue
							}
							for y := c.Range().Min(); y <= c.Range().Max(); y++ {
								id := c.Block(uint8(x&15), int16(y), uint8(z&15), 0)
								name, props, _ := c.BlockRegistry().RuntimeIDToState(id)
								switch {
								case name == "minecraft:packed_ice":
									packedIce++
								case strings.HasPrefix(name, "minecraft:stripped_") && strings.HasSuffix(name, "_log"):
									strippedLogs++
									if props["pillar_axis"] == nil {
										t.Errorf("shipwreck timber at (%d, %d, %d) has no axis", x, y, z)
									}
								}
							}
						}
					}
				}
			}
			if structure == "igloo" && packedIce != 2 {
				t.Errorf("igloo at %v has %d packed-ice blocks, want two windows", start, packedIce)
			}
			if structure == "shipwreck" && (strippedLogs == 0 || lootChests == 0) {
				t.Errorf("shipwreck at %v has %d stripped logs and %d loot chests", start, strippedLogs, lootChests)
			}
		})
	}
}

func TestStructurePiecesAcrossChunks(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 13579, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	want := Piece{Min: cube.Pos{1667, 39, -1853}, Max: cube.Pos{1724, 61, -1796}}
	for _, chunk := range []world.ChunkPos{{104, -116}, {106, -114}, {107, -113}} {
		got, err := g.StructurePieces("monument", chunk)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("chunk %v: monument pieces %v, error %v", chunk, got, err)
		}
	}
	if got, err := g.StructurePieces("monument", world.ChunkPos{103, -116}); err != nil || len(got) != 0 {
		t.Errorf("outside chunk: monument pieces %v, error %v", got, err)
	}
}

func TestStructurePiecesByName(t *testing.T) {
	overworld, nether := dimensionGenerator(t, world.Overworld), dimensionGenerator(t, world.Nether)
	for _, tc := range []struct {
		g         *Generator
		structure string
		chunk     world.ChunkPos
		want      Piece
	}{
		{nether, "fortress", world.ChunkPos{-18, -14}, Piece{Min: cube.Pos{-276, 62, -225}, Max: cube.Pos{-258, 71, -221}}},
		{nether, "bastion_remnant", world.ChunkPos{-116, -12}, Piece{Min: cube.Pos{-1842, 29, -197}, Max: cube.Pos{-1829, 64, -179}}},
		{overworld, "pillager_outpost", world.ChunkPos{78, 144}, Piece{Min: cube.Pos{1248, 63, 2289}, Max: cube.Pos{1263, 92, 2304}}},
		{overworld, "ancient_city", world.ChunkPos{45, -50}, Piece{Min: cube.Pos{722, -51, -785}, Max: cube.Pos{742, -37, -768}}},
		{overworld, "swamp_hut", world.ChunkPos{-17, 22}, Piece{Min: cube.Pos{-272, 64, 352}, Max: cube.Pos{-264, 70, 358}}},
	} {
		got, err := tc.g.StructurePieces(tc.structure, tc.chunk)
		if err != nil || !slices.Contains(got, tc.want) {
			t.Errorf("%s pieces in %v = %v, error %v, want %v among them", tc.structure, tc.chunk, got, err, tc.want)
		}
	}
	if got, err := overworld.StructurePieces("fortress", world.ChunkPos{-18, -14}); err != nil || len(got) != 0 {
		t.Errorf("fortress pieces in the Overworld = %v, error %v", got, err)
	}
}
