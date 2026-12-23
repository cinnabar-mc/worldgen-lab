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
	"fmt"
	"unicode/utf8"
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
		pieces[i] = readPiece(raw[i*24:])
	}
	return pieces, nil
}

func readPiece(raw []byte) (piece Piece) {
	for _, corner := range [2]*cube.Pos{&piece.Min, &piece.Max} {
		for axis := range corner {
			corner[axis] = int(int32(binary.LittleEndian.Uint32(raw)))
			raw = raw[4:]
		}
	}
	return
}

// StructureStart groups pieces by their placement chunk and index in the requested names.
// Index each piece only in chunks within MinChunk and MaxChunk (both inclusive).
type StructureStart struct {
	NameIndex          int
	Chunk              world.ChunkPos
	MinChunk, MaxChunk world.ChunkPos
	Pieces             []Piece
}

// StructurePiecesRegion returns the random-spread structure pieces that the individual
// StructurePieces calls would find in an inclusive rectangle of up to 64 by 64 chunks.
// It accepts up to 64 names and includes starts outside the rectangle when their pieces
// reach into it. Result order is unspecified.
func (g *Generator) StructurePiecesRegion(names []string, min, max world.ChunkPos) ([]StructureStart, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return nil, errors.New("Steel generator is closed")
	}
	for axis, lo := range min {
		hi := max[axis]
		if lo < -1_800_000 || hi > 1_800_000 || lo > hi || hi-lo >= 64 {
			return nil, errors.New("invalid structure region")
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	if len(names) > 64 {
		return nil, errors.New("too many structure names")
	}
	var inline [128]byte
	packed := inline[:0]
	for _, name := range names {
		if len(name) == 0 || len(name) > 255 || !utf8.ValidString(name) {
			return nil, errors.New("invalid structure name")
		}
		packed = append(packed, byte(len(name)))
		packed = append(packed, name...)
	}
	result := C.steel_structure_pieces_region(g.native.handle, (*C.uint8_t)(unsafe.Pointer(&packed[0])), C.size_t(len(packed)),
		C.int32_t(min[0]), C.int32_t(min[1]), C.int32_t(max[0]), C.int32_t(max[1]))
	defer C.steel_buffer_free(result)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return nil, errors.New(string(raw))
	}
	return decodeStructureRegion(raw, len(names))
}

var errInvalidStructureRegion = errors.New("invalid Steel structure region")

func decodeStructureRegion(raw []byte, names int) ([]StructureStart, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	const header, pieceBytes = 32, 24
	if len(raw) < 8 {
		return nil, errInvalidStructureRegion
	}
	startCount := int(binary.LittleEndian.Uint32(raw))
	pieceCount := int(binary.LittleEndian.Uint32(raw[4:]))
	raw = raw[8:]
	if startCount <= 0 || startCount > len(raw)/header || pieceCount < startCount ||
		pieceCount != (len(raw)-startCount*header)/pieceBytes || (len(raw)-startCount*header)%pieceBytes != 0 {
		return nil, errInvalidStructureRegion
	}
	starts := make([]StructureStart, startCount)
	pieces := make([]Piece, pieceCount)
	for i := range starts {
		if len(raw) < header {
			return nil, errInvalidStructureRegion
		}
		name := int(binary.LittleEndian.Uint32(raw))
		count := int(binary.LittleEndian.Uint32(raw[28:]))
		if name < 0 || name >= names || count <= 0 || count > len(pieces) || count > (len(raw)-header)/pieceBytes {
			return nil, errInvalidStructureRegion
		}
		readChunk := func(offset int) world.ChunkPos {
			return world.ChunkPos{int32(binary.LittleEndian.Uint32(raw[offset:])), int32(binary.LittleEndian.Uint32(raw[offset+4:]))}
		}
		starts[i] = StructureStart{name, readChunk(4), readChunk(12), readChunk(20), pieces[:count:count]}
		raw = raw[header:]
		for j := range count {
			pieces[j] = readPiece(raw[j*pieceBytes:])
		}
		raw = raw[count*pieceBytes:]
		pieces = pieces[count:]
	}
	if len(raw) != 0 || len(pieces) != 0 {
		return nil, errInvalidStructureRegion
	}
	return starts, nil
}
