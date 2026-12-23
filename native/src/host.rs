//! A bounded per-seed generation host with event-driven chunk completion.
use crate::encoding::DESCRIPTORS;
use crate::{region, stream, structures};
use rustc_hash::FxHashMap;
use std::collections::VecDeque;
use std::future::pending;
use std::sync::{Arc, LazyLock, Mutex, OnceLock, mpsc};
use std::thread::JoinHandle;
use std::time::Duration;
use steel_core::bootstrap::init_globals;
use steel_core::entity::damage::DamageHistory;
use steel_core::level_data::{GameTimeSource, WorldGenerationSettings};
use steel_core::world::{World, WorldConfig, WorldStorageConfig};
use steel_core::worldgen::{
    ChunkGenerator, ChunkGeneratorType, EndGenerator, NetherGenerator, OverworldGenerator,
};
use steel_registry::dimension_type::DimensionTypeRef;
use steel_registry::vanilla_dimension_types;
use steel_utils::types::{Difficulty, GameType};
use steel_utils::{BlockPos, Identifier};
use steel_worldgen::biomes::BiomeSourceKind;
use tokio::{
    runtime::Runtime,
    sync::{mpsc as queue, oneshot, watch},
};

pub(crate) static RUNTIME: LazyLock<Arc<Runtime>> = LazyLock::new(|| {
    Arc::new(
        tokio::runtime::Builder::new_multi_thread()
            .worker_threads(2)
            .enable_all()
            .build()
            .expect("runtime"),
    )
});

/// The vanilla dimension that a context generates.
#[derive(Clone, Copy, PartialEq, Eq, Hash)]
pub(crate) enum Dimension {
    Overworld,
    Nether,
    End,
}

impl Dimension {
    /// Returns the dimension that the C interface numbers as `id`.
    pub(crate) fn from_id(id: u8) -> Self {
        match id {
            0 => Self::Overworld,
            1 => Self::Nether,
            2 => Self::End,
            _ => panic!("unknown dimension {id}"),
        }
    }
}

/// A bounded request queue and one per-seed host; generation itself runs on Rayon.
pub struct Context {
    pub(crate) workers: usize,
    pub(crate) cache_chunks: usize,
    pub(crate) deterministic: bool,
    generator: Arc<ChunkGeneratorType>,
    starts: structures::Starts,
    strongholds: OnceLock<Vec<u8>>,
    pool: Arc<rayon::ThreadPool>,
    jobs: queue::Sender<Option<Job>>,
    host: Mutex<Option<JoinHandle<()>>>,
}

/// One requested chunk and the channel that wakes its synchronous cgo caller.
pub(crate) type ChunkBytes = Result<Arc<Vec<u8>>, String>;

pub(crate) struct Job {
    pub(crate) pos: (i32, i32),
    pub(crate) reply: oneshot::Sender<ChunkBytes>,
}

impl Context {
    /// Starts a streaming host, or a fixed-region host when `deterministic`, and waits for it.
    pub(crate) fn new(
        dimension: Dimension,
        seed: i64,
        workers: usize,
        cache_chunks: usize,
        deterministic: bool,
    ) -> Self {
        let (jobs, receiver) = queue::channel(workers * 2);
        let (ready, initialized) = mpsc::sync_channel(1);
        let host = std::thread::Builder::new()
            .name("steel-host".into())
            .spawn(move || {
                let pool = Arc::new(
                    rayon::ThreadPoolBuilder::new()
                        .num_threads(workers)
                        .stack_size(16 * 1024 * 1024)
                        .build()
                        .expect("generation pool"),
                );
                let generator = pool.install(|| create_generator(dimension, seed, &pool));
                let damage_history = Arc::new(DamageHistory::default());
                if ready.send((generator.clone(), pool.clone())).is_err() {
                    return;
                }
                if deterministic {
                    RUNTIME.block_on(serve(
                        seed,
                        generator,
                        pool,
                        damage_history,
                        receiver,
                        cache_chunks,
                    ));
                } else {
                    RUNTIME.block_on(stream::serve(
                        seed,
                        generator,
                        pool,
                        damage_history,
                        receiver,
                    ));
                }
            })
            .expect("host thread");
        let (generator, pool) = initialized.recv().expect("Steel host initialization");
        Self {
            generator,
            starts: structures::Starts::default(),
            strongholds: OnceLock::new(),
            pool,
            workers,
            cache_chunks,
            deterministic,
            jobs,
            host: Mutex::new(Some(host)),
        }
    }

    pub(crate) fn strongholds(&self) -> Vec<u8> {
        self.strongholds
            .get_or_init(|| {
                let id = Identifier::vanilla_static("stronghold");
                let plan = self
                    .generator
                    .structure_generator()
                    .and_then(|g| g.locate_plan_for_structures(std::slice::from_ref(&id)))
                    .expect("missing stronghold placement");
                let mut starts = Vec::new();
                for candidate in plan.ring_candidates(BlockPos::new(0, 64, 0)) {
                    if let Some(pos) = self
                        .generator
                        .structure_start(candidate.chunk_pos, &id)
                        .and_then(|s| s.placement_reference_pos())
                    {
                        for coord in [pos.x(), pos.y(), pos.z()] {
                            starts.extend_from_slice(&coord.to_ne_bytes());
                        }
                    }
                }
                starts
            })
            .clone()
    }

    pub(crate) fn structure_pieces(&self, name: &str, cx: i32, cz: i32) -> Vec<u8> {
        assert!(cx.abs_diff(0) <= 1_800_000 && cz.abs_diff(0) <= 1_800_000);
        structures::pieces(&self.starts, &self.generator, name, cx, cz)
    }

    pub(crate) fn locate_structure(
        &self,
        name: &str,
        x: i32,
        z: i32,
        radius: i32,
        skip: &[BlockPos],
        cancel: Option<&watch::Sender<bool>>,
    ) -> Result<Vec<u8>, &'static str> {
        assert!(x.abs_diff(0) <= 29_000_000 && z.abs_diff(0) <= 29_000_000);
        structures::locate(
            &self.starts,
            &self.generator,
            name,
            BlockPos::new(x, 0, z),
            radius.clamp(0, 100),
            skip,
            cancel,
        )
    }

    pub(crate) fn surface_biomes(
        &self,
        x: i32,
        z: i32,
        step: i32,
        width: i32,
        length: i32,
    ) -> Vec<u8> {
        assert!(x.abs_diff(0) <= 30_000_000 && z.abs_diff(0) <= 30_000_000);
        assert!((1..=64).contains(&step));
        assert!((1..=512).contains(&width) && (1..=512).contains(&length));
        self.pool
            .install(|| crate::biomes::surface(&self.generator, x, z, step, width, length))
    }

    pub(crate) fn generate(
        &self,
        cx: i32,
        cz: i32,
        cancel: Option<&watch::Sender<bool>>,
    ) -> Result<Arc<Vec<u8>>, String> {
        assert!(
            cx.abs_diff(0) <= 1_800_000 && cz.abs_diff(0) <= 1_800_000,
            "chunk outside supported world border"
        );
        RUNTIME.block_on(async {
            let generate = async {
                let (reply, result) = oneshot::channel();
                self.jobs
                    .send(Some(Job {
                        pos: (cx, cz),
                        reply,
                    }))
                    .await
                    .map_err(|_| "Steel host stopped".to_owned())?;
                result.await.map_err(|_| "Steel host stopped".to_owned())?
            };
            tokio::select! {
                biased;
                () = when_cancelled(cancel) => Err("Steel chunk generation cancelled".to_owned()),
                result = tokio::time::timeout(Duration::from_secs(120), generate) => {
                    result.unwrap_or_else(|_| Err("Steel chunk generation timed out".to_owned()))
                }
            }
        })
    }
}

pub(crate) async fn when_cancelled(cancel: Option<&watch::Sender<bool>>) {
    match cancel {
        Some(cancel) => {
            let _ = cancel.subscribe().wait_for(|value| *value).await;
        }
        None => pending().await,
    }
}

impl Drop for Context {
    /// Drains the owning host after the final handle and all cgo calls have finished.
    fn drop(&mut self) {
        let _ = self.jobs.blocking_send(None);
        if let Some(host) = self.host.lock().expect("host lock").take() {
            let _ = host.join();
        }
    }
}

/// Serves a bounded cache from fixed regions, independently of caller arrival order.
async fn serve(
    seed: i64,
    generator: Arc<ChunkGeneratorType>,
    pool: Arc<rayon::ThreadPool>,
    damage_history: Arc<DamageHistory>,
    mut jobs: queue::Receiver<Option<Job>>,
    cache_chunks: usize,
) {
    let mut cache: FxHashMap<(i32, i32), Arc<Vec<u8>>> = FxHashMap::default();
    let mut order = VecDeque::new();
    let mut regions: VecDeque<((i32, i32), region::Outputs)> = VecDeque::new();
    while let Some(Some(job)) = jobs.recv().await {
        if job.reply.is_closed() {
            continue;
        }
        if let Some(bytes) = cache.get(&job.pos) {
            let _ = job.reply.send(Ok(Arc::clone(bytes)));
            continue;
        }
        let key = (job.pos.0.div_euclid(region::WIDTH), job.pos.1);
        if !regions.iter().any(|(current, _)| *current == key) {
            match region::generate(seed, key, Arc::clone(&generator), &damage_history, &pool).await
            {
                Ok(outputs) => {
                    regions.push_back((key, outputs));
                    while regions.len() > 2 {
                        regions.pop_front();
                    }
                }
                Err(error) => {
                    let _ = job.reply.send(Err(error));
                    continue;
                }
            }
        }
        let Some((_, outputs)) = regions.iter().find(|(current, _)| *current == key) else {
            unreachable!("generated region");
        };
        let bytes = Arc::clone(&outputs[job.pos.0.rem_euclid(region::WIDTH) as usize]);
        cache.insert(job.pos, Arc::clone(&bytes));
        order.push_back(job.pos);
        while cache.len() > cache_chunks {
            if let Some(oldest) = order.pop_front() {
                cache.remove(&oldest);
            }
        }
        let _ = job.reply.send(Ok(bytes));
    }
}

/// Initializes immutable seeded generator data once for the owning context.
fn create_generator(
    dimension: Dimension,
    seed: i64,
    pool: &Arc<rayon::ThreadPool>,
) -> Arc<ChunkGeneratorType> {
    init_globals();
    LazyLock::force(&DESCRIPTORS);
    let seed = seed as u64;
    Arc::new(match dimension {
        Dimension::Overworld => {
            let biomes = BiomeSourceKind::overworld(seed);
            ChunkGeneratorType::Overworld(OverworldGenerator::new(None, biomes, seed, pool))
        }
        Dimension::Nether => {
            let biomes = BiomeSourceKind::nether(seed);
            ChunkGeneratorType::Nether(NetherGenerator::new(None, biomes, seed, pool))
        }
        Dimension::End => {
            let biomes = BiomeSourceKind::end(seed);
            ChunkGeneratorType::End(EndGenerator::new(None, biomes, seed, pool))
        }
    })
}

/// Returns the dimension type and sea level that belong to a generator.
pub(crate) fn dimension_of(generator: &ChunkGeneratorType) -> (DimensionTypeRef, i32) {
    match generator {
        ChunkGeneratorType::Nether(_) => (&vanilla_dimension_types::THE_NETHER, 32),
        ChunkGeneratorType::End(_) => (&vanilla_dimension_types::THE_END, 0),
        _ => (&vanilla_dimension_types::OVERWORLD, 63),
    }
}

/// Opens a disposable world using the existing immutable, seeded generator.
pub(crate) async fn open_world(
    seed: i64,
    generator: Arc<ChunkGeneratorType>,
    damage_history: &Arc<DamageHistory>,
    pool: &Arc<rayon::ThreadPool>,
) -> Arc<World> {
    let (dimension, sea_level) = dimension_of(&generator);
    let config = WorldConfig {
        damage_history: Arc::clone(damage_history),
        game_time_source: GameTimeSource::Primary,
        storage: WorldStorageConfig::RamOnly,
        level_data_path: None,
        generator,
        generation_settings: WorldGenerationSettings::from_generator_config(
            dimension.key.clone(),
            &toml::Value::Table(Default::default()),
            dimension.key.clone(),
            dimension.min_y,
            dimension.height,
        ),
        view_distance: 2,
        simulation_distance: 2,
        max_chained_neighbor_updates: 1_000_000,
        compression: None,
        is_flat: false,
        sea_level,
        default_gamemode: GameType::Survival,
        difficulty: Difficulty::Normal,
    };
    World::new_with_config(
        Arc::clone(&RUNTIME),
        dimension.key.clone(),
        dimension,
        seed,
        config,
        Arc::clone(pool),
    )
    .await
    .expect("create Steel world")
}

/// Drains generation and unload jobs before discarding a bounded generation region.
pub(crate) async fn close_world(world: &Arc<World>) {
    let map = &world.chunk_map;
    map.stop_generation_refill_loop();
    map.cancel_token.cancel();
    map.task_tracker.close();
    map.task_tracker.wait().await;
}

/// Converts a host panic into an error returned through the C interface.
pub(crate) fn panic_message(error: Box<dyn std::any::Any + Send>) -> String {
    error
        .downcast_ref::<String>()
        .cloned()
        .or_else(|| {
            error
                .downcast_ref::<&str>()
                .map(|message| (*message).to_owned())
        })
        .unwrap_or_else(|| "Steel generation panicked".to_owned())
}
