//! Versioned section palettes for the C interface, independent of registry numbering.
use rustc_hash::FxHashMap as HashMap;
use std::sync::LazyLock;
use steel_core::chunk::Chunk;
use steel_core::chunk::section::{ChunkSection, Sections};
use steel_core::world::World;
use steel_core::worldgen::ChunkGenerator;
use steel_registry::blocks::block_state_ext::BlockStateExt;
use steel_registry::{REGISTRY, RegistryExt};
use steel_utils::BlockStateId;
use steel_utils::{BlockPos, BoundingBox, Direction, Identifier};
use steel_worldgen::structure::ocean_monument::OceanMonumentChildPieceKind;
use steel_worldgen::structure::{ProceduralPieceData, StructurePiecePayload};

pub(crate) static DESCRIPTORS: LazyLock<Vec<Vec<u8>>> = LazyLock::new(|| {
    let mut descriptors = Vec::new();
    while let Ok(index) = u16::try_from(descriptors.len()) {
        let id = BlockStateId(index);
        if REGISTRY.blocks.by_state_id(id).is_none() {
            break;
        }
        let mut descriptor = Vec::new();
        string(&mut descriptor, &state_key(id));
        string(&mut descriptor, &state_key(id.get_block().default_state()));
        let water = steel_registry::fluid::is_water_fluid(id.get_fluid_state().fluid_id)
            && id.get_block().key != steel_registry::vanilla_blocks::WATER.key;
        descriptor.push(u8::from(id.is_solid()) | (u8::from(water) << 1));
        descriptors.push(descriptor);
    }
    descriptors
});

/// Writes a length-prefixed UTF-8 string to the bridge stream.
fn string(out: &mut Vec<u8>, value: &str) {
    let len = u16::try_from(value.len()).expect("state name too long");
    out.extend_from_slice(&len.to_le_bytes());
    out.extend_from_slice(value.as_bytes());
}

/// Formats a Java state by name and sorted properties, independently of registry numbering.
fn state_key(id: BlockStateId) -> String {
    let block = id.get_block();
    let mut key = block.key.to_string();
    let mut properties: Vec<_> = REGISTRY.blocks.properties(id).collect();
    properties.sort_unstable();
    if !properties.is_empty() {
        key.push('[');
        key.push_str(
            &properties
                .into_iter()
                .map(|(k, v)| format!("{k}={v}"))
                .collect::<Vec<_>>()
                .join(","),
        );
        key.push(']');
    }
    key
}

/// Exports section palettes, x-fastest block indices and 4×4×4 biome indices.
pub(crate) fn encode(world: &World, chunk: &Chunk) -> Vec<u8> {
    let mut out = Vec::with_capacity(210_000);
    out.extend_from_slice(b"SWG3");
    out.extend_from_slice(&(-64_i16).to_le_bytes());
    out.extend_from_slice(&24_u16.to_le_bytes());
    let sections = chunk.sections();
    // Y-then-Z-then-X order across the whole chunk, so each section is one contiguous slice.
    let mut blocks = vec![BlockStateId::default(); sections.sections.len() * 4096];
    let mut column = Vec::new();
    for z in 0..16 {
        for x in 0..16 {
            sections.read_column_into(x, z, &mut column);
            for (y, id) in column.iter().enumerate() {
                blocks[(y * 16 + z) * 16 + x] = *id;
            }
        }
    }
    for (holder, states) in sections.sections.iter().zip(blocks.chunks_exact(4096)) {
        let section = holder.read();
        let (palette, indices) = if states.iter().all(|id| *id == states[0]) {
            (vec![states[0]], vec![0_u16; 4096])
        } else {
            let mut palette = Vec::new();
            let mut lookup = HashMap::default();
            let indices = states
                .iter()
                .map(|id| {
                    *lookup.entry(id.0).or_insert_with(|| {
                        palette.push(*id);
                        (palette.len() - 1) as u16
                    })
                })
                .collect::<Vec<_>>();
            (palette, indices)
        };
        out.extend_from_slice(&(palette.len() as u16).to_le_bytes());
        for id in palette {
            out.extend_from_slice(&DESCRIPTORS[usize::from(id.0)]);
        }
        for index in indices {
            out.extend_from_slice(&index.to_le_bytes());
        }
        let mut palette = Vec::new();
        let mut lookup = HashMap::default();
        let mut indices = Vec::with_capacity(64);
        for y in 0..4 {
            for z in 0..4 {
                for x in 0..4 {
                    let id = section.biomes.get(x, y, z);
                    let n = *lookup.entry(id).or_insert_with(|| {
                        palette.push(id);
                        (palette.len() - 1) as u16
                    });
                    indices.push(n);
                }
            }
        }
        out.extend_from_slice(&(palette.len() as u16).to_le_bytes());
        for id in palette {
            string(
                &mut out,
                &REGISTRY
                    .biomes
                    .by_id(usize::from(id))
                    .expect("biome")
                    .key
                    .to_string(),
            );
        }
        for index in indices {
            out.extend_from_slice(&index.to_le_bytes());
        }
    }
    let mut loot_chests = chunk
        .get_block_entities()
        .into_iter()
        .filter_map(|entity| {
            if entity.get_block_state().get_block() != &steel_registry::vanilla_blocks::CHEST {
                return None;
            }
            let loot = entity.as_randomizable_container()?.loot_table()?;
            let pos = entity.get_block_pos().0;
            Some((
                (
                    pos.x.rem_euclid(16) as u8,
                    pos.z.rem_euclid(16) as u8,
                    pos.y as i16,
                ),
                loot,
            ))
        })
        .collect::<Vec<_>>();
    loot_chests.sort_unstable_by_key(|(pos, _)| *pos);
    out.extend_from_slice(
        &u16::try_from(loot_chests.len())
            .expect("loot chest count")
            .to_le_bytes(),
    );
    for ((x, z, y), loot) in loot_chests {
        out.extend_from_slice(&[x, z]);
        out.extend_from_slice(&y.to_le_bytes());
        string(&mut out, &loot.loot_table().to_string());
        out.extend_from_slice(&loot.seed().to_le_bytes());
    }
    let elders = monument_elders(world, chunk);
    out.extend_from_slice(&(elders.len() as u16).to_le_bytes());
    for (x, z, y) in elders {
        out.extend_from_slice(&[x, z]);
        out.extend_from_slice(&y.to_le_bytes());
    }
    out
}

fn monument_elders(world: &World, chunk: &Chunk) -> Vec<(u8, u8, i16)> {
    let id = Identifier::vanilla_static("monument");
    let references = chunk.structure_references();
    let Some(origins) = references.get(&id) else {
        return Vec::new();
    };
    let mut elders = Vec::new();
    for &origin in origins.iter() {
        let sections = (0..24).map(|_| ChunkSection::new_empty()).collect();
        let start = Chunk::new(
            Sections::from_owned(sections),
            origin,
            -64,
            384,
            std::sync::Weak::new(),
        );
        world
            .chunk_map
            .world_gen_context
            .generator
            .create_structures(&start);
        let starts = start.structure_starts();
        let Some(monument) = starts.get(&id) else {
            continue;
        };
        for piece in &monument.pieces {
            let StructurePiecePayload::Procedural(ProceduralPieceData::OceanMonument(data)) =
                &piece.payload
            else {
                continue;
            };
            for child in &data.child_pieces {
                let (x, y, z) = match child.kind {
                    OceanMonumentChildPieceKind::WingRoom { main_design: 0 } => (11, 2, 16),
                    OceanMonumentChildPieceKind::WingRoom { .. } => (11, 5, 13),
                    OceanMonumentChildPieceKind::Penthouse => (6, 1, 6),
                    _ => continue,
                };
                let pos = monument_pos(child.bounding_box, piece.orientation, x, y, z);
                if pos.x().div_euclid(16) == chunk.pos().0.x
                    && pos.z().div_euclid(16) == chunk.pos().0.y
                {
                    elders.push((
                        pos.x().rem_euclid(16) as u8,
                        pos.z().rem_euclid(16) as u8,
                        pos.y() as i16,
                    ));
                }
            }
        }
    }
    elders.sort_unstable();
    elders.dedup();
    elders
}

fn monument_pos(
    b: BoundingBox,
    orientation: Option<Direction>,
    x: i32,
    y: i32,
    z: i32,
) -> BlockPos {
    let (x, z) = match orientation {
        Some(Direction::North) => (b.min_x() + x, b.max_z() - z),
        Some(Direction::South) => (b.min_x() + x, b.min_z() + z),
        Some(Direction::West) => (b.max_x() - z, b.min_z() + x),
        Some(Direction::East) => (b.min_x() + z, b.min_z() + x),
        _ => return BlockPos::new(x, y, z),
    };
    BlockPos::new(x, b.min_y() + y, z)
}
