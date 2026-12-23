//! SteelMC generation exposed through an owned-buffer C interface.
mod biomes;
mod encoding;
mod host;
mod region;
mod stream;
mod structures;
use host::{Context, Dimension};
use rustc_hash::FxHashMap as HashMap;
use std::panic::{AssertUnwindSafe, catch_unwind};
use std::sync::{Arc, LazyLock, Mutex, Weak};

static CONTEXTS: LazyLock<Mutex<HashMap<(Dimension, i64), Weak<Context>>>> =
    LazyLock::new(Mutex::default);
/// Rust-owned bytes; callers must release them once using steel_buffer_free.
#[repr(C)]
pub struct Buffer {
    pub data: *mut u8,
    pub len: usize,
    pub failed: u8,
}

impl Buffer {
    /// Transfers a byte slice to the C caller.
    fn new(data: Vec<u8>, failed: bool) -> Self {
        let mut bytes = data.into_boxed_slice();
        let result = Self {
            data: bytes.as_mut_ptr(),
            len: bytes.len(),
            failed: u8::from(failed),
        };
        std::mem::forget(bytes);
        result
    }
}

/// Contains a panic inside Rust and returns its text as an error buffer.
fn guarded(f: impl FnOnce() -> Vec<u8>) -> Buffer {
    match catch_unwind(AssertUnwindSafe(f)) {
        Ok(bytes) => Buffer::new(bytes, false),
        Err(error) => Buffer::new(host::panic_message(error).into_bytes(), true),
    }
}

/// Acquires a shared context for a dimension (0 overworld, 1 Nether, 2 End) and seed. The error output must point to writable Buffer storage.
///
/// # Safety
/// `error` must be valid for one Buffer write. Free the returned handle once, after all calls finish.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_context_new(
    dimension: u8,
    seed: i64,
    workers: u32,
    cache_chunks: u32,
    deterministic: u8,
    error: *mut Buffer,
) -> *mut Arc<Context> {
    let mut handle = std::ptr::null_mut();
    let result = guarded(|| {
        let dimension = Dimension::from_id(dimension);
        let workers = workers as usize;
        let cache_chunks = cache_chunks as usize;
        let deterministic = deterministic != 0;
        assert!(
            (1..=256).contains(&workers),
            "native workers must be 1..256"
        );
        assert!(
            (1..=4096).contains(&cache_chunks),
            "cache chunks must be 1..4096"
        );
        let mut contexts = CONTEXTS.lock().expect("context registry lock");
        contexts.retain(|_, value| value.strong_count() != 0);
        let context =
            if let Some(context) = contexts.get(&(dimension, seed)).and_then(Weak::upgrade) {
                if context.workers != workers
                    || context.cache_chunks != cache_chunks
                    || context.deterministic != deterministic
                {
                    drop(contexts);
                    panic!("seed already open with different generation settings");
                }
                context
            } else {
                let context = Arc::new(Context::new(
                    dimension,
                    seed,
                    workers,
                    cache_chunks,
                    deterministic,
                ));
                contexts.insert((dimension, seed), Arc::downgrade(&context));
                context
            };
        handle = Box::into_raw(Box::new(context));
        Vec::new()
    });
    unsafe {
        error.write(result);
    }
    handle
}

/// Generates one chunk using a live context; concurrent calls may share the same handle.
///
/// # Safety
/// `handle` must come from steel_context_new and stay alive until the call returns.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_generate_chunk(
    handle: *const Arc<Context>,
    cx: i32,
    cz: i32,
) -> Buffer {
    guarded(|| unsafe { (&*handle).generate(cx, cz) })
}

/// # Safety
/// The context must stay alive until the stronghold lookup returns.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_strongholds(handle: *const Arc<Context>) -> Buffer {
    guarded(|| unsafe { (&*handle).strongholds() })
}

/// # Safety
/// The context must remain alive during the query and `name` must point to `len` bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_structure_pieces(
    handle: *const Arc<Context>,
    name: *const u8,
    len: usize,
    cx: i32,
    cz: i32,
) -> Buffer {
    guarded(|| unsafe {
        let name = std::str::from_utf8(std::slice::from_raw_parts(name, len))
            .expect("structure name is not UTF-8");
        (&*handle).structure_pieces(name, cx, cz)
    })
}

/// # Safety
/// The context and `len` bytes of `names` must remain alive during the query.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_structure_pieces_region(
    handle: *const Arc<Context>,
    names: *const u8,
    len: usize,
    min_x: i32,
    min_z: i32,
    max_x: i32,
    max_z: i32,
) -> Buffer {
    guarded(|| unsafe {
        let valid_axis = |min: i32, max: i32| {
            min >= -1_800_000 && max <= 1_800_000 && min <= max && max - min < 64
        };
        assert!(
            valid_axis(min_x, max_x) && valid_axis(min_z, max_z),
            "invalid structure region"
        );
        assert!((1..=64 * 256).contains(&len), "invalid structure names");
        let mut input = std::slice::from_raw_parts(names, len);
        let mut names = Vec::new();
        while let Some((&size, rest)) = input.split_first() {
            assert!(size > 0 && names.len() < 64, "invalid structure names");
            let (name, rest) = rest.split_at(usize::from(size));
            let name = std::str::from_utf8(name).expect("structure name is not UTF-8");
            names.push(steel_utils::Identifier::vanilla(name.to_owned()));
            input = rest;
        }
        (&*handle).structure_pieces_region(
            &names,
            steel_utils::ChunkPos::new(min_x, min_z),
            steel_utils::ChunkPos::new(max_x, max_z),
        )
    })
}

/// # Safety
/// The context must remain alive during the query, `name` must point to `len`
/// bytes and `skip` to `skip_len` positions of three little endian int32s each.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_locate_structure(
    handle: *const Arc<Context>,
    name: *const u8,
    len: usize,
    x: i32,
    z: i32,
    radius: i32,
    skip: *const u8,
    skip_len: usize,
) -> Buffer {
    guarded(|| unsafe {
        let name = std::str::from_utf8(std::slice::from_raw_parts(name, len))
            .expect("structure name is not UTF-8");
        let skip = if skip_len == 0 {
            Vec::new()
        } else {
            std::slice::from_raw_parts(skip, skip_len * 12)
                .chunks_exact(12)
                .map(|pos| {
                    let axis = |i: usize| i32::from_le_bytes(pos[i..i + 4].try_into().unwrap());
                    steel_utils::BlockPos::new(axis(0), axis(4), axis(8))
                })
                .collect()
        };
        (&*handle).locate_structure(name, x, z, radius, &skip)
    })
}

/// # Safety
/// The context must remain alive during the query.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_surface_biomes(
    handle: *const Arc<Context>,
    x: i32,
    z: i32,
    step: i32,
    width: i32,
    length: i32,
) -> Buffer {
    guarded(|| unsafe { (&*handle).surface_biomes(x, z, step, width, length) })
}

/// Releases one context handle after its final generation call.
///
/// # Safety
/// `handle` must be a live handle from steel_context_new and must be freed only once.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_context_free(handle: *mut Arc<Context>) {
    unsafe {
        drop(Box::from_raw(handle));
    }
}

/// Releases a buffer allocated by this library, including error buffers.
///
/// # Safety
/// The buffer must have been returned by this library and must be freed only once.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn steel_buffer_free(buffer: Buffer) {
    unsafe {
        drop(Box::from_raw(std::ptr::slice_from_raw_parts_mut(
            buffer.data,
            buffer.len,
        )));
    }
}
