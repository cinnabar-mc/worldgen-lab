package generator

/*
#cgo LDFLAGS: -L${SRCDIR}/../native/target/release -lsteel_bridge
#cgo darwin LDFLAGS: -framework Security -framework CoreFoundation -framework SystemConfiguration -liconv
#cgo linux LDFLAGS: -ldl -lm -lpthread
#include "../native/steel.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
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

// generate copies an owned Rust result before releasing the native allocation.
func (n *nativeContext) generate(x, z int32) ([]byte, error) {
	result := C.steel_generate_chunk(n.handle, C.int32_t(x), C.int32_t(z))
	defer C.steel_buffer_free(result)
	data := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))...)
	if result.failed != 0 {
		return nil, errors.New(string(data))
	}
	return data, nil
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
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return nil, errors.New(string(raw))
	}
	if len(raw)%12 != 0 {
		return nil, errors.New("invalid stronghold coordinates")
	}
	starts := make([]cube.Pos, len(raw)/12)
	for i := range starts {
		for axis := range starts[i] {
			starts[i][axis] = int(int32(binary.LittleEndian.Uint32(raw)))
			raw = raw[4:]
		}
	}
	return starts, nil
}

// LocateStructure returns the position of the structure, such as "monument" or
// "village_plains", that starts nearest to a block, looking at most radius steps
// of its placement grid out. Positions in skip are passed over. It returns false
// if none was found.
func (g *Generator) LocateStructure(structure string, x, z, radius int, skip []cube.Pos) (cube.Pos, bool, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return cube.Pos{}, false, errors.New("Steel generator is closed")
	}
	name := []byte(structure)
	if len(name) == 0 {
		return cube.Pos{}, false, errors.New("empty structure name")
	}
	skipped := make([]byte, 0, len(skip)*12+1)
	for _, pos := range skip {
		for _, v := range pos {
			skipped = binary.LittleEndian.AppendUint32(skipped, uint32(int32(v)))
		}
	}
	skipped = append(skipped, 0)
	result := C.steel_locate_structure(g.native.handle, (*C.uint8_t)(unsafe.Pointer(&name[0])), C.size_t(len(name)),
		C.int32_t(x), C.int32_t(z), C.int32_t(radius), (*C.uint8_t)(unsafe.Pointer(&skipped[0])), C.size_t(len(skip)))
	defer C.steel_buffer_free(result)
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
