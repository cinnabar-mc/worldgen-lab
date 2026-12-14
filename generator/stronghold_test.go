package generator

import (
	"slices"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
)

func TestStrongholdStarts(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	starts, err := g.Strongholds()
	if err != nil {
		t.Fatal(err)
	}
	if len(starts) != 128 || starts[0] != (cube.Pos{1716, 7, 772}) {
		t.Fatalf("unexpected strongholds: %d starts, first %v", len(starts), starts[:min(len(starts), 1)])
	}
	again, err := g.Strongholds()
	if err != nil || !slices.Equal(starts, again) {
		t.Fatalf("inconsistent strongholds: %v", err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Strongholds(); err == nil {
		t.Fatal("lookup after close succeeded")
	}
}
