package generator

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func BenchmarkWave5Parity(b *testing.B) {
	for _, dim := range []struct {
		name string
		dim  world.Dimension
		x, z int32
	}{
		{"overworld", world.Overworld, 0, 0},
		{"nether", world.Nether, -128, -53},
		{"end", world.End, 0, -98},
	} {
		b.Run(dim.name, func(b *testing.B) {
			world.DefaultBlockRegistry.Finalize()
			g, err := (Config{Workers: 8, Dimension: dim.dim, Deterministic: true}).New(b.Context(), 42, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				b.Fatal(err)
			}
			defer g.Close()
			x0, z0 := dim.x, dim.z
			if dim.dim == world.Overworld {
				pos, ok, err := g.LocateStructure("village_plains", 0, 0, 100, nil)
				if err != nil || !ok {
					b.Fatalf("locate parity fixture: %v, %v", ok, err)
				}
				x0, z0 = int32(pos.X()>>11)*128, int32(pos.Z()>>4)-8
			}
			out, err := os.Create("wave5-parity-" + dim.name + ".tsv")
			if err != nil {
				b.Fatal(err)
			}
			defer out.Close()
			tr, err := g.translator(world.DefaultBlockRegistry)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				for z := z0; z < z0+16; z++ {
					for x := x0; x < x0+128; x++ {
						pos := world.ChunkPos{x, z}
						data, err := g.native.generate(b.Context(), x, z)
						if err != nil {
							b.Fatal(err)
						}
						column := &chunk.Column{Chunk: chunk.New(world.DefaultBlockRegistry, dim.dim.Range())}
						rawHash := sha256.Sum256(data.bytes())
						_, err = fillColumn(pos, column, tr, data.bytes())
						data.free()
						if err != nil {
							b.Fatal(err)
						}
						bes, err := json.Marshal(column.BlockEntities)
						if err != nil {
							b.Fatal(err)
						}
						if _, err := fmt.Fprintf(out, "%s\t%d\t%d\t%x\t%x\t%x\t%d\t%d\n", dim.name, x, z, rawHash, chunkHash(column.Chunk), sha256.Sum256(bes), len(column.BlockEntities), len(column.Entities)); err != nil {
							b.Fatal(err)
						}
					}
				}
			}
		})
	}
}

func BenchmarkWave5Locate(b *testing.B) {
	for _, name := range []string{"village_snowy", "monument", "mansion", "shipwreck", "ocean_ruin_cold", "buried_treasure", "stronghold"} {
		b.Run(name, func(b *testing.B) {
			var first time.Duration
			var found any
			var failure error
			var hits int
			g, err := (Config{Workers: 4}).New(b.Context(), 42, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				b.Fatal(err)
			}
			defer g.Close()
			for b.Loop() {
				start := time.Now()
				if name == "stronghold" {
					positions, err := g.Strongholds()
					found, failure, hits = len(positions), err, len(positions)
				} else {
					pos, ok, err := g.LocateStructure(name, 0, 0, 100, nil)
					found, failure = pos, err
					if ok {
						hits++
					}
				}
				if first == 0 {
					first = time.Since(start)
				}
			}
			b.ReportMetric(float64(first)/float64(time.Millisecond), "first-ms")
			b.Logf("result=%v hits=%d err=%v", found, hits, failure)
		})
	}
}
