package generator

/*
#cgo LDFLAGS: -L${SRCDIR}/../native/target/release -lsteel_bridge
#cgo darwin LDFLAGS: -framework Security -framework CoreFoundation -framework SystemConfiguration -liconv
#cgo linux LDFLAGS: -ldl -lm -lpthread
#include "../native/steel.h"
*/
import "C"

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"unsafe"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
)

var nativeDimensions = map[world.Dimension]uint8{world.Overworld: 0, world.Nether: 1, world.End: 2}

// nativeContext owns a Rust handle. Generator's lock guards its lifetime.
type nativeContext struct{ handle *C.SteelContext }

// openNative acquires the process's shared Steel context for this dimension and seed.
func openNative(dimension uint8, seed int64, workers, cacheChunks int, deterministic bool) (*nativeContext, error) {
	var mode C.uint8_t
	if deterministic {
		mode = 1
	}
	var result C.SteelBuffer
	handle := C.steel_context_new(C.uint8_t(dimension), C.int64_t(seed), C.uint32_t(workers), C.uint32_t(cacheChunks), mode, &result)
	defer C.steel_buffer_free(result)
	if result.failed != 0 {
		return nil, errors.New(string(unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))))
	}
	return &nativeContext{handle: handle}, nil
}

type nativeChunk struct{ buffer C.SteelBuffer }

func (c nativeChunk) bytes() []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(c.buffer.data)), int(c.buffer.len))
}

func (c nativeChunk) free() { C.steel_buffer_free(c.buffer) }

func nativeCancellation(ctx context.Context) (*C.SteelCancel, func()) {
	if ctx.Done() == nil {
		return nil, func() {}
	}
	token := C.steel_cancel_new()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		C.steel_cancel_request(token)
		close(done)
	})
	return token, func() {
		if !stop() {
			<-done
		}
		C.steel_cancel_free(token)
	}
}

func (n *nativeContext) generate(ctx context.Context, x, z int32) (nativeChunk, error) {
	token, release := nativeCancellation(ctx)
	defer release()
	result := nativeChunk{C.steel_generate_chunk(n.handle, C.int32_t(x), C.int32_t(z), token)}
	if err := ctx.Err(); err != nil {
		result.free()
		return nativeChunk{}, err
	}
	if result.buffer.failed != 0 {
		err := errors.New(string(result.bytes()))
		result.free()
		return nativeChunk{}, err
	}
	return result, nil
}

// close releases this handle after all its generation calls have finished.
func (n *nativeContext) close() { C.steel_context_free(n.handle) }

func (g *Generator) Strongholds() ([]cube.Pos, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return nil, errors.New("Steel generator is closed")
	}
	result := C.steel_strongholds(g.native.handle)
	defer C.steel_buffer_free(result)
	if result.failed != 0 {
		return nil, errors.New(string(unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))))
	}
	coords := unsafe.Slice((*[3]int32)(unsafe.Pointer(result.data)), int(result.len)/12)
	starts := make([]cube.Pos, len(coords))
	for i, c := range coords {
		starts[i] = cube.Pos{int(c[0]), int(c[1]), int(c[2])}
	}
	return starts, nil
}

// LocateStructure returns the position of the structure, such as "monument" or
// "village_plains", that starts nearest to a block, looking at most radius steps
// of its placement grid out. Positions in skip are passed over. It returns false
// if none was found.
func (g *Generator) LocateStructure(structure string, x, z, radius int, skip []cube.Pos) (cube.Pos, bool, error) {
	return g.LocateStructureContext(context.Background(), structure, x, z, radius, skip)
}

// LocateStructureContext searches with cancellation. Call it outside the world tick.
func (g *Generator) LocateStructureContext(ctx context.Context, structure string, x, z, radius int, skip []cube.Pos) (cube.Pos, bool, error) {
	if err := ctx.Err(); err != nil {
		return cube.Pos{}, false, err
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return cube.Pos{}, false, errors.New("Steel generator is closed")
	}
	name := []byte(structure)
	if len(name) == 0 {
		return cube.Pos{}, false, errors.New("empty structure name")
	}
	if x < -29_000_000 || x > 29_000_000 || z < -29_000_000 || z > 29_000_000 {
		return cube.Pos{}, false, errors.New("structure search outside supported world border")
	}
	radius = max(0, min(100, radius))
	skipped := make([]byte, 0, len(skip)*12+1)
	for _, pos := range skip {
		for _, v := range pos {
			skipped = binary.LittleEndian.AppendUint32(skipped, uint32(int32(v)))
		}
	}
	skipped = append(skipped, 0)
	token, release := nativeCancellation(ctx)
	defer release()
	result := C.steel_locate_structure(g.native.handle, (*C.uint8_t)(unsafe.Pointer(&name[0])), C.size_t(len(name)),
		C.int32_t(x), C.int32_t(z), C.int32_t(radius), (*C.uint8_t)(unsafe.Pointer(&skipped[0])), C.size_t(len(skip)), token)
	defer C.steel_buffer_free(result)
	if err := ctx.Err(); err != nil {
		return cube.Pos{}, false, err
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return cube.Pos{}, false, errors.New(string(raw))
	}
	if len(raw) != 12 {
		return cube.Pos{}, false, nil
	}
	var pos cube.Pos
	for axis := range pos {
		pos[axis] = int(int32(binary.LittleEndian.Uint32(raw[axis*4:])))
	}
	return pos, true, nil
}

// SurfaceBiomes returns the biomes of width by length places, step blocks apart,
// row by row from a block. The area does not need to be generated.
func (g *Generator) SurfaceBiomes(x, z, step, width, length int) ([]world.Biome, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return nil, errors.New("Steel generator is closed")
	}
	result := C.steel_surface_biomes(g.native.handle, C.int32_t(x), C.int32_t(z), C.int32_t(step), C.int32_t(width), C.int32_t(length))
	defer C.steel_buffer_free(result)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return nil, errors.New(string(raw))
	}
	r := wireReader{data: raw}
	palette := make([]world.Biome, r.u16())
	for i := range palette {
		name := r.text()
		id, ok := g.table.Biomes[name]
		if !ok {
			id = g.table.Biomes["minecraft:plains"]
		}
		if palette[i], ok = world.BiomeByID(int(id)); !ok {
			return nil, fmt.Errorf("unknown biome %q", name)
		}
	}
	biomes := make([]world.Biome, width*length)
	for i := range biomes {
		index := int(r.u16())
		if r.err != nil {
			return nil, r.err
		}
		if index >= len(palette) {
			return nil, errors.New("invalid Steel biome index")
		}
		biomes[i] = palette[index]
	}
	return biomes, nil
}

// Piece is the box that one piece of a structure occupies, both corners included.
type Piece struct{ Min, Max cube.Pos }

// StructurePieces returns the pieces of a structure, such as "fortress" or
// "monument", that reach into a chunk.
func (g *Generator) StructurePieces(structure string, pos world.ChunkPos) ([]Piece, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return nil, errors.New("Steel generator is closed")
	}
	name := []byte(structure)
	if len(name) == 0 {
		return nil, errors.New("empty structure name")
	}
	result := C.steel_structure_pieces(g.native.handle, (*C.uint8_t)(unsafe.Pointer(&name[0])), C.size_t(len(name)), C.int32_t(pos[0]), C.int32_t(pos[1]))
	defer C.steel_buffer_free(result)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return nil, errors.New(string(raw))
	}
	if len(raw)%24 != 0 {
		return nil, errors.New("invalid structure pieces")
	}
	pieces := make([]Piece, len(raw)/24)
	for i := range pieces {
		for _, corner := range []*cube.Pos{&pieces[i].Min, &pieces[i].Max} {
			for axis := range corner {
				corner[axis] = int(int32(binary.LittleEndian.Uint32(raw)))
				raw = raw[4:]
			}
		}
	}
	return pieces, nil
}
