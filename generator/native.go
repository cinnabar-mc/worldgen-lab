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

// nativeContext owns a Rust handle. Generator's lock guards its lifetime.
type nativeContext struct{ handle *C.SteelContext }

// openNative acquires the process's shared Steel context for this seed.
func openNative(seed int64, workers, cacheChunks int, deterministic bool) (*nativeContext, error) {
	var mode C.uint8_t
	if deterministic {
		mode = 1
	}
	var result C.SteelBuffer
	handle := C.steel_context_new(C.int64_t(seed), C.uint32_t(workers), C.uint32_t(cacheChunks), mode, &result)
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

func (g *Generator) MonumentOrigin(pos world.ChunkPos) (cube.Pos, bool, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.native == nil {
		return cube.Pos{}, false, errors.New("Steel generator is closed")
	}
	result := C.steel_monument_origin(g.native.handle, C.int32_t(pos[0]), C.int32_t(pos[1]))
	defer C.steel_buffer_free(result)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(result.data)), int(result.len))
	if result.failed != 0 {
		return cube.Pos{}, false, errors.New(string(raw))
	}
	switch len(raw) {
	case 0:
		return cube.Pos{}, false, nil
	case 12:
		at := cube.Pos{}
		for axis := range at {
			at[axis] = int(int32(binary.LittleEndian.Uint32(raw[axis*4:])))
		}
		return at, true, nil
	default:
		return cube.Pos{}, false, errors.New("invalid monument origin")
	}
}
