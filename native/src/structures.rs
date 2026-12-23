use crate::host::{RUNTIME, when_cancelled};
use rayon::prelude::*;
use rustc_hash::{FxHashMap, FxHashSet};
use std::collections::VecDeque;
use std::sync::{Arc, LazyLock, Mutex};
use std::time::{Duration, Instant};
use steel_core::worldgen::{ChunkGenerator, ChunkGeneratorType};
use steel_utils::{BlockPos, ChunkPos, Identifier};
use steel_worldgen::structure::squared_distance;
use tokio::sync::{Semaphore, watch};

const REACH: u32 = 10;
const CACHE_ENTRIES: usize = 16_384;
const CACHE_PIECE_CORNERS: usize = 131_072;
const LOCATE_TIMEOUT: Duration = Duration::from_secs(4);
const LOCATE_EXPIRED: &str = "Steel structure search timed out or was cancelled";

static SEARCH_POOL: LazyLock<rayon::ThreadPool> = LazyLock::new(|| {
    rayon::ThreadPoolBuilder::new()
        .num_threads(std::thread::available_parallelism().map_or(1, |n| n.get().min(4)))
        .thread_name(|index| format!("steel-locate-{index}"))
        .stack_size(16 * 1024 * 1024)
        .build()
        .expect("structure search pool")
});
static SEARCHES: Semaphore = Semaphore::const_new(1);

type CacheKey = (Identifier, ChunkPos);
type Corners = Arc<[[i32; 6]]>;

#[derive(Default)]
pub(crate) struct Starts(Mutex<StartCache>);

#[derive(Default)]
struct StartCache {
    entries: FxHashMap<CacheKey, CachedStart>,
    order: VecDeque<CacheKey>,
    piece_corners: usize,
}

#[derive(Clone)]
enum CachedStart {
    Absent,
    Present,
    WithPieces(Corners),
}

impl CachedStart {
    fn corner_count(&self) -> usize {
        match self {
            Self::WithPieces(corners) => corners.len(),
            Self::Absent | Self::Present => 0,
        }
    }
}

impl Starts {
    fn get(&self, key: &CacheKey) -> Option<CachedStart> {
        self.0
            .lock()
            .expect("structure start cache")
            .entries
            .get(key)
            .cloned()
    }

    fn store(&self, key: CacheKey, mut start: CachedStart) {
        let mut cache = self.0.lock().expect("structure start cache");
        let previous = cache.entries.get(&key);
        let old_corners = previous.map_or(0, CachedStart::corner_count);
        if previous.is_some() && !matches!(start, CachedStart::WithPieces(_)) {
            return;
        }
        if cache.piece_corners - old_corners + start.corner_count() > CACHE_PIECE_CORNERS {
            if old_corners != 0 {
                return;
            }
            start = CachedStart::Present;
        }
        cache.piece_corners += start.corner_count();
        cache.piece_corners -= old_corners;
        if cache.entries.insert(key.clone(), start).is_some() {
            return;
        }
        cache.order.push_back(key);
        if cache.order.len() > CACHE_ENTRIES {
            let oldest = cache.order.pop_front().expect("oldest structure start");
            if let Some(removed) = cache.entries.remove(&oldest) {
                cache.piece_corners -= removed.corner_count();
            }
        }
    }

    fn has(&self, generator: &ChunkGeneratorType, structure: &Identifier, pos: ChunkPos) -> bool {
        let key = (structure.clone(), pos);
        if let Some(found) = self.get(&key) {
            return !matches!(found, CachedStart::Absent);
        }
        let found = generator.has_structure_start(pos, structure);
        self.store(
            key,
            if found {
                CachedStart::Present
            } else {
                CachedStart::Absent
            },
        );
        found
    }

    fn at(
        &self,
        generator: &ChunkGeneratorType,
        structure: &Identifier,
        pos: ChunkPos,
    ) -> Option<Corners> {
        let key = (structure.clone(), pos);
        match self.get(&key) {
            Some(CachedStart::Absent) => return None,
            Some(CachedStart::WithPieces(pieces)) => return Some(pieces),
            _ => {}
        }
        let found: Option<Corners> = generator.structure_start(pos, structure).map(|start| {
            start
                .pieces
                .iter()
                .map(|piece| {
                    let bounds = &piece.bounding_box;
                    [
                        bounds.min_x(),
                        bounds.min_y(),
                        bounds.min_z(),
                        bounds.max_x(),
                        bounds.max_y(),
                        bounds.max_z(),
                    ]
                })
                .collect()
        });
        let cached = match &found {
            Some(pieces) if pieces.len() <= 1024 => CachedStart::WithPieces(pieces.clone()),
            Some(_) => CachedStart::Present,
            None => CachedStart::Absent,
        };
        self.store(key, cached);
        found
    }
}

pub(crate) fn locate(
    starts: &Starts,
    generator: &ChunkGeneratorType,
    name: &str,
    origin: BlockPos,
    radius: i32,
    skip: &[BlockPos],
    cancel: Option<&watch::Sender<bool>>,
) -> Result<Vec<u8>, &'static str> {
    let structure = Identifier::vanilla(name.to_owned());
    let Some(plan) = generator
        .structure_generator()
        .and_then(|g| g.locate_plan_for_structures(std::slice::from_ref(&structure)))
    else {
        return Ok(Vec::new());
    };
    let deadline = Instant::now() + LOCATE_TIMEOUT;
    let _permit = RUNTIME.block_on(async {
        tokio::select! {
            biased;
            () = when_cancelled(cancel) => Err(LOCATE_EXPIRED),
            res = tokio::time::timeout(LOCATE_TIMEOUT, SEARCHES.acquire()) => {
                res.map_err(|_| LOCATE_EXPIRED)?.map_err(|_| LOCATE_EXPIRED)
            }
        }
    })?;
    let cancelled = || Instant::now() >= deadline || cancel.is_some_and(|c| *c.borrow());
    let skip: FxHashSet<_> = skip.iter().copied().collect();
    let present = |candidate: &steel_worldgen::structure::StructureLocateCandidate| {
        !cancelled() && starts.has(generator, &structure, candidate.chunk_pos)
    };
    SEARCH_POOL.install(|| {
        for shell in 0..=radius {
            if cancelled() {
                return Err(LOCATE_EXPIRED);
            }
            let mut candidates = plan.random_spread_candidates_at_radius(origin, shell);
            candidates.retain(|candidate| !skip.contains(&candidate.locate_pos));
            candidates.sort_by_key(|candidate| {
                let pos = candidate.locate_pos;
                squared_distance(BlockPos::new(pos.0.x, 0, pos.0.z), origin)
            });
            let result = candidates
                .par_iter()
                .find_first(|candidate| present(candidate));
            if cancelled() {
                return Err(LOCATE_EXPIRED);
            }
            if let Some(found) = result {
                let pos = found.locate_pos;
                return Ok([pos.0.x, pos.0.y, pos.0.z]
                    .into_iter()
                    .flat_map(i32::to_le_bytes)
                    .collect());
            }
        }
        Ok(Vec::new())
    })
}

pub(crate) fn pieces(
    starts: &Starts,
    generator: &ChunkGeneratorType,
    name: &str,
    cx: i32,
    cz: i32,
) -> Vec<u8> {
    let structure = Identifier::vanilla(name.to_owned());
    let Some(plan) = generator
        .structure_generator()
        .and_then(|g| g.locate_plan_for_structures(std::slice::from_ref(&structure)))
    else {
        return Vec::new();
    };
    let (x, z) = (cx * 16, cz * 16);
    let mut corners = Vec::new();
    for radius in 0..=1 {
        for candidate in plan.random_spread_candidates_at_radius(BlockPos::new(x, 0, z), radius) {
            let at = candidate.chunk_pos;
            if at.0.x.abs_diff(cx) > REACH || at.0.y.abs_diff(cz) > REACH {
                continue;
            }
            let Some(pieces) = starts.at(generator, &structure, at) else {
                continue;
            };
            for bounds in pieces.iter() {
                let [min_x, _, min_z, max_x, _, max_z] = *bounds;
                if min_x <= x + 15 && max_x >= x && min_z <= z + 15 && max_z >= z {
                    corners.extend(bounds.iter().flat_map(|value| value.to_le_bytes()));
                }
            }
        }
    }
    corners
}
