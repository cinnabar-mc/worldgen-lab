package generator

import (
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

func TestMonumentOriginAcrossStructureChunks(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 13579, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	want := cube.Pos{1667, 39, -1853}
	for _, chunk := range []world.ChunkPos{{104, -116}, {106, -114}, {107, -113}} {
		got, found, err := g.MonumentOrigin(chunk)
		if err != nil || !found || got != want {
			t.Errorf("chunk %v: monument origin %v, found %t, error %v", chunk, got, found, err)
		}
	}
	if _, found, err := g.MonumentOrigin(world.ChunkPos{103, -116}); err != nil || found {
		t.Errorf("outside chunk: monument found %t, error %v", found, err)
	}
}
