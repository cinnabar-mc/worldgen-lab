#ifndef STEEL_BRIDGE_H
#define STEEL_BRIDGE_H
#include <stdint.h>
#include <stddef.h>
/* Opaque, shared context of a seed and a dimension: 0 overworld, 1 Nether, 2 End. Never free it while generation is in flight. */
typedef struct SteelContext SteelContext;
typedef struct SteelCancel SteelCancel;
/* All returned bytes belong to Rust and must be released exactly once. */
typedef struct { const uint8_t *data; size_t len; const void *owner; uint8_t failed; } SteelBuffer;
SteelContext *steel_context_new(uint8_t dimension, int64_t seed, uint32_t workers, uint32_t cache_chunks, uint8_t deterministic, SteelBuffer *error);
SteelBuffer steel_generate_chunk(const SteelContext *context, int32_t cx, int32_t cz, const SteelCancel *cancel);
SteelCancel *steel_cancel_new(void);
void steel_cancel_request(const SteelCancel *cancel);
void steel_cancel_free(SteelCancel *cancel);
SteelBuffer steel_strongholds(const SteelContext *context);
SteelBuffer steel_structure_pieces(const SteelContext *context, const uint8_t *name, size_t len, int32_t cx, int32_t cz);
SteelBuffer steel_locate_structure(const SteelContext *context, const uint8_t *name, size_t len, int32_t x, int32_t z, int32_t radius, const uint8_t *skip, size_t skip_len, const SteelCancel *cancel);
SteelBuffer steel_surface_biomes(const SteelContext *context, int32_t x, int32_t z, int32_t step, int32_t width, int32_t length);
void steel_context_free(SteelContext *context);
void steel_buffer_free(SteelBuffer buffer);
#endif
