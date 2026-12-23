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
    create_starts(generator, at).structure_starts_mut().remove(structure)
}

fn create_starts(generator: &ChunkGeneratorType, at: ChunkPos) -> Chunk {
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
    chunk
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

pub(crate) fn region_pieces(
    generator: &ChunkGeneratorType,
    names: &[Identifier],
    min: ChunkPos,
    max: ChunkPos,
) -> Vec<u8> {
    let Some(plan) = generator
        .structure_generator()
        .and_then(|g| g.locate_plan_for_structures(names))
    else {
        return Vec::new();
    };
    let mut candidates = Vec::new();
    plan.visit_random_spread_region(min, max, REACH as i32, |at, min, max, structures| {
        candidates.push((at, min, max, structures));
    });
    candidates.sort_unstable_by_key(|(at, ..)| (at.0.x, at.0.y));

    let mut result = vec![0; 8];
    let mut start_count = 0u32;
    let mut piece_count = 0u32;
    for candidates in candidates.chunk_by(|a, b| a.0 == b.0) {
        let at = candidates[0].0;
        let chunk = create_starts(generator, at);
        let starts = chunk.structure_starts();
        for &(_, min, max, structures) in candidates {
            for (index, name) in names.iter().enumerate() {
                if !structures.contains(name) {
                    continue;
                }
                let Some(start) = starts.get(name) else {
                    continue;
                };
                let header = result.len();
                result.resize(header + 32, 0);
                let mut count = 0;
                for bounds in start.pieces.iter().map(|piece| &piece.bounding_box) {
                    if bounds.max_x() >> 4 < min.0.x
                        || bounds.min_x() >> 4 > max.0.x
                        || bounds.max_z() >> 4 < min.0.y
                        || bounds.min_z() >> 4 > max.0.y
                    {
                        continue;
                    }
                    for coord in [
                        bounds.min_x(),
                        bounds.min_y(),
                        bounds.min_z(),
                        bounds.max_x(),
                        bounds.max_y(),
                        bounds.max_z(),
                    ] {
                        result.extend_from_slice(&coord.to_le_bytes());
                    }
                    count += 1;
                }
                if count == 0 {
                    result.truncate(header);
                    continue;
                }
                let fields = [
                    index as i32,
                    at.0.x,
                    at.0.y,
                    min.0.x,
                    min.0.y,
                    max.0.x,
                    max.0.y,
                    count,
                ];
                for (field, value) in result[header..header + 32].chunks_exact_mut(4).zip(fields) {
                    field.copy_from_slice(&value.to_le_bytes());
                }
                start_count += 1;
                piece_count += count as u32;
            }
        }
    }
    if start_count == 0 {
        return Vec::new();
    }
    result[..4].copy_from_slice(&start_count.to_le_bytes());
    result[4..8].copy_from_slice(&piece_count.to_le_bytes());
    result
}
