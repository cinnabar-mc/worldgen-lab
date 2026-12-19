package generator

import (
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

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
