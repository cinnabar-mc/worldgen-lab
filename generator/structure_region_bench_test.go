package generator

import (
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/df-mc/dragonfly/server/world"
)

func BenchmarkStructurePiecesRegion(b *testing.B) {
	for _, tc := range []struct {
		name      string
		dim       world.Dimension
		min       world.ChunkPos
		hasPieces bool
	}{
		{"overworld", world.Overworld, world.ChunkPos{32, -32}, true},
		{"ancient_city", world.Overworld, world.ChunkPos{32, -64}, true},
		{"nether", world.Nether, world.ChunkPos{-16, -16}, true},
		{"empty_overworld", world.Overworld, world.ChunkPos{-16, -16}, false},
		{"empty_end", world.End, world.ChunkPos{-16, -16}, false},
	} {
		max := world.ChunkPos{tc.min[0] + 31, tc.min[1] + 31}
		modes := []string{"region", "old"}
		if tc.name == "ancient_city" {
			modes = append(modes, "without_city", "city_only")
		}
		for _, mode := range modes {
			b.Run(tc.name+"/"+mode, func(b *testing.B) {
				g := structureBenchmarkGenerator(b, tc.dim)
				names := spawningStructureNames
				switch mode {
				case "without_city":
					names = names[:len(names)-1]
				case "city_only":
					names = names[len(names)-1:]
				}
				starts, err := g.StructurePiecesRegion(names, tc.min, max)
				if err != nil || mode != "without_city" && (len(starts) != 0) != tc.hasPieces {
					b.Fatalf("fixture: got %d starts, error %v", len(starts), err)
				}
				if mode == "city_only" {
					b.Logf("%d ancient city starts, %d pieces", len(starts), len(starts[0].Pieces))
				}
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					switch mode {
					case "old":
						for x := tc.min[0]; x <= max[0]; x++ {
							for z := tc.min[1]; z <= max[1]; z++ {
								if err := oldSpawningStructurePieces(g, world.ChunkPos{x, z}); err != nil {
									b.Fatal(err)
								}
							}
						}
					default:
						if _, err := g.StructurePiecesRegion(names, tc.min, max); err != nil {
							b.Fatal(err)
						}
					}
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*1024), "ns/chunk")
			})
		}
	}
}

func BenchmarkStructureRegionContention(b *testing.B) {
	b.Run("nether", func(b *testing.B) {
		benchmarkStructureContention(b, world.Nether, world.ChunkPos{-16, -16})
	})
	b.Run("ancient_city", func(b *testing.B) {
		benchmarkStructureContention(b, world.Overworld, world.ChunkPos{32, -64})
	})
}

func benchmarkStructureContention(b *testing.B, dim world.Dimension, min world.ChunkPos) {
	max := world.ChunkPos{min[0] + 31, min[1] + 31}
	for _, mode := range []string{"idle_old", "idle_region", "terrain_only", "terrain_old", "terrain_region"} {
		b.Run(mode, func(b *testing.B) {
			var totalTerrain, totalLookups int
			var totalTime time.Duration
			var latencies []time.Duration
			for b.Loop() {
				b.StopTimer()
				g, err := (Config{Dimension: dim, Workers: 4}).New(b.Context(), 42, nil)
				if err != nil {
					b.Fatal(err)
				}
				loaded := mode == "terrain_only" || mode == "terrain_old" || mode == "terrain_region"
				var stop atomic.Bool
				var next, completed atomic.Uint32
				var workers sync.WaitGroup
				if loaded {
					for range 8 {
						workers.Go(func() {
							for !stop.Load() {
								i := int32(next.Add(1) - 1)
								_, err := g.native.generate(i%32+min[0], i/32+min[1])
								if err != nil {
									b.Error(err)
									return
								}
								completed.Add(1)
							}
						})
					}
					warmupDeadline := time.Now().Add(20 * time.Second)
					for completed.Load() < 32 && time.Now().Before(warmupDeadline) {
						time.Sleep(10 * time.Millisecond)
					}
					if completed.Load() < 32 {
						stop.Store(true)
						workers.Wait()
						g.Close()
						b.Fatal("terrain warmup did not finish")
					}
				}
				before := completed.Load()
				b.StartTimer()
				start := time.Now()
				deadline := start.Add(5 * time.Second)
				var lookupErr error
				if mode == "terrain_only" {
					time.Sleep(time.Until(deadline))
				} else {
					for i := int32(0); time.Now().Before(deadline); i++ {
						begin := time.Now()
						switch mode {
						case "terrain_old", "idle_old":
							lookupErr = oldSpawningStructurePieces(g, world.ChunkPos{i%32 + min[0], i/32%32 + min[1]})
						default:
							_, lookupErr = g.StructurePiecesRegion(spawningStructureNames, min, max)
						}
						if lookupErr != nil {
							break
						}
						latencies = append(latencies, time.Since(begin))
						totalLookups++
					}
				}
				totalTime += time.Since(start)
				totalTerrain += int(completed.Load() - before)
				b.StopTimer()
				stop.Store(true)
				workers.Wait()
				g.Close()
				if lookupErr != nil {
					b.Fatal(lookupErr)
				}
			}
			if totalLookups > 0 {
				sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
				b.ReportMetric(float64(latencies[(len(latencies)-1)*50/100].Microseconds()), "p50-us/lookup")
				b.ReportMetric(float64(latencies[(len(latencies)-1)*95/100].Microseconds()), "p95-us/lookup")
				b.ReportMetric(float64(latencies[len(latencies)-1].Microseconds()), "max-us/lookup")
				b.ReportMetric(float64(totalLookups)/totalTime.Seconds(), "lookups/s")
			}
			if totalTerrain > 0 {
				b.ReportMetric(float64(totalTerrain)/totalTime.Seconds(), "terrain-chunks/s")
			}
		})
	}
}

func structureBenchmarkGenerator(b *testing.B, dim world.Dimension) *Generator {
	b.Helper()
	g, err := (Config{Dimension: dim, Workers: 4}).New(b.Context(), 42, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { g.Close() })
	return g
}

func oldSpawningStructurePieces(g *Generator, pos world.ChunkPos) error {
	for _, name := range spawningStructureNames {
		if _, err := g.StructurePieces(name, pos); err != nil {
			return err
		}
	}
	return nil
}
