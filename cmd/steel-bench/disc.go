package main

import (
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/cinnabar-mc/worldgen-lab/generator"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

type discResult struct {
	Center                   world.ChunkPos
	Workers, Radius, Chunks  int
	Seconds, ChunksPerSecond float64
	FirstMS, P50MS, P99MS    float64
	PeakRSSBytes             uint64
}

func generateDisc(gen *generator.Generator, dim world.Dimension, workers, radius int, seed int64) discResult {
	random := rand.New(rand.NewPCG(uint64(seed), 0))
	center := world.ChunkPos{int32(4096 + random.IntN(65536)), int32(4096 + random.IntN(65536))}
	var positions []world.ChunkPos
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			if x*x+z*z <= radius*radius {
				positions = append(positions, world.ChunkPos{center[0] + int32(x), center[1] + int32(z)})
			}
		}
	}
	distance := func(pos world.ChunkPos) int32 {
		x, z := pos[0]-center[0], pos[1]-center[1]
		return x*x + z*z
	}
	slices.SortStableFunc(positions, func(a, b world.ChunkPos) int { return int(distance(a) - distance(b)) })
	jobs := make(chan int)
	done := make(chan time.Duration, len(positions))
	latencies := make([]time.Duration, len(positions))
	var group sync.WaitGroup
	start := time.Now()
	for range workers {
		group.Go(func() {
			for i := range jobs {
				began := time.Now()
				gen.GenerateColumn(positions[i], &chunk.Column{Chunk: chunk.New(world.DefaultBlockRegistry, dim.Range())})
				finished := time.Now()
				latencies[i] = finished.Sub(began)
				done <- finished.Sub(start)
			}
		})
	}
	for i := range positions {
		jobs <- i
	}
	close(jobs)
	group.Wait()
	elapsed := time.Since(start)
	close(done)
	first := elapsed
	for completed := range done {
		first = min(first, completed)
	}
	slices.Sort(latencies)
	ms := func(value time.Duration) float64 { return float64(value) / float64(time.Millisecond) }
	percentile := func(p int) float64 { return ms(latencies[(p*len(latencies)+99)/100-1]) }
	return discResult{center, workers, radius, len(positions), elapsed.Seconds(), float64(len(positions)) / elapsed.Seconds(), ms(first), percentile(50), percentile(99), peakRSS()}
}
