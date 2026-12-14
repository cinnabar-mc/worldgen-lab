package generator

import (
	"slices"
	"testing"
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
	if len(starts) == 0 {
		t.Fatal("no strongholds found")
	}
	t.Logf("%d starts, first %v", len(starts), starts[0])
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
