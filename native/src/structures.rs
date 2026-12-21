use crate::host::dimension_of;
use steel_core::chunk::Chunk;
use steel_core::chunk::section::{ChunkSection, Sections};
use steel_core::worldgen::{ChunkGenerator, ChunkGeneratorType};
use steel_utils::{BlockPos, ChunkPos, Identifier};
use steel_worldgen::structure::{StructureStart, squared_distance};

/// The farthest a piece of a structure lies from the chunk that it starts in.
const REACH: u32 = 10;

fn start(
    generator: &ChunkGeneratorType,
    structure: &Identifier,
    at: ChunkPos,
) -> Option<StructureStart> {
    let (dimension, _) = dimension_of(generator);
    let sections = (0..dimension.height / 16)
        .map(|_| ChunkSection::new_empty())
        .collect();
    let chunk = Chunk::new(
        Sections::from_owned(sections),
        at,
        dimension.min_y,
        dimension.height,
        std::sync::Weak::new(),
    );
    generator.create_structures(&chunk);
    chunk.structure_starts_mut().remove(structure)
}

/// Returns the locate position of the structure that starts nearest to a block,
/// searching the placement grid shell by shell up to `radius` steps out, as
/// vanilla's `/locate` does. Positions in `skip` are passed over. The result is
/// empty if no structure was found.
pub(crate) fn locate(
    generator: &ChunkGeneratorType,
    name: &str,
    x: i32,
    z: i32,
    radius: i32,
    skip: &[BlockPos],
) -> Vec<u8> {
    let structure = Identifier::vanilla(name.to_owned());
    let Some(plan) = generator
        .structure_generator()
        .and_then(|g| g.locate_plan_for_structures(std::slice::from_ref(&structure)))
    else {
        return Vec::new();
    };
    let origin = BlockPos::new(x, 0, z);
    for shell in 0..=radius {
        let nearest = plan
            .random_spread_candidates_at_radius(origin, shell)
            .into_iter()
            .filter(|candidate| !skip.contains(&candidate.locate_pos))
            .filter(|candidate| start(generator, &structure, candidate.chunk_pos).is_some())
            .min_by_key(|candidate| {
                let pos = candidate.locate_pos;
                squared_distance(BlockPos::new(pos.0.x, 0, pos.0.z), origin)
            });
        if let Some(found) = nearest {
            let pos = found.locate_pos;
            return [pos.0.x, pos.0.y, pos.0.z]
                .into_iter()
                .flat_map(i32::to_le_bytes)
                .collect();
        }
    }
    Vec::new()
}

/// Returns the corners of every piece of a structure that reaches into a chunk.
pub(crate) fn pieces(generator: &ChunkGeneratorType, name: &str, cx: i32, cz: i32) -> Vec<u8> {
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
            let Some(start) = start(generator, &structure, at) else {
                continue;
            };
            for bounds in start.pieces.iter().map(|piece| &piece.bounding_box) {
                if bounds.min_x() > x + 15
                    || bounds.max_x() < x
                    || bounds.min_z() > z + 15
                    || bounds.max_z() < z
                {
                    continue;
                }
                corners.extend(
                    [
                        bounds.min_x(),
                        bounds.min_y(),
                        bounds.min_z(),
                        bounds.max_x(),
                        bounds.max_y(),
                        bounds.max_z(),
                    ]
                    .into_iter()
                    .flat_map(i32::to_le_bytes),
                );
            }
        }
    }
    corners
}
