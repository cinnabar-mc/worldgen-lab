use steel_core::chunk::Chunk;
use steel_core::chunk::section::{ChunkSection, Sections};
use steel_core::worldgen::{ChunkGenerator, ChunkGeneratorType};
use steel_utils::{BlockPos, ChunkPos, Identifier};
use steel_worldgen::structure::StructureStart;

pub(crate) fn start(generator: &ChunkGeneratorType, at: ChunkPos) -> Option<StructureStart> {
    let sections = (0..24).map(|_| ChunkSection::new_empty()).collect();
    let chunk = Chunk::new(
        Sections::from_owned(sections),
        at,
        -64,
        384,
        std::sync::Weak::new(),
    );
    generator.create_structures(&chunk);
    chunk
        .structure_starts_mut()
        .remove(&Identifier::vanilla_static("monument"))
}

pub(crate) fn origin(generator: &ChunkGeneratorType, cx: i32, cz: i32) -> Vec<u8> {
    let id = Identifier::vanilla_static("monument");
    let Some(plan) = generator
        .structure_generator()
        .and_then(|g| g.locate_plan_for_structures(std::slice::from_ref(&id)))
    else {
        return Vec::new();
    };
    let x = cx * 16;
    let z = cz * 16;
    let at = BlockPos::new(x, 39, z);
    for radius in 0..=1 {
        for candidate in plan.random_spread_candidates_at_radius(at, radius) {
            let candidate = candidate.chunk_pos;
            if candidate.0.x.abs_diff(cx) > 2 || candidate.0.y.abs_diff(cz) > 2 {
                continue;
            }
            let Some(bounds) = start(generator, candidate).and_then(|s| s.bounding_box) else {
                continue;
            };
            if bounds.min_x() > x + 15
                || bounds.max_x() < x
                || bounds.min_z() > z + 15
                || bounds.max_z() < z
            {
                continue;
            }
            return [bounds.min_x(), bounds.min_y(), bounds.min_z()]
                .into_iter()
                .flat_map(i32::to_le_bytes)
                .collect();
        }
    }
    Vec::new()
}
