//! Versioned section palettes for the C interface, independent of registry numbering.
use rustc_hash::FxHashMap as HashMap;
use std::sync::LazyLock;
use steel_core::chunk::Chunk;
use steel_registry::blocks::block_state_ext::BlockStateExt;
use steel_registry::{REGISTRY, RegistryExt};
use steel_utils::BlockStateId;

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
pub(crate) fn string(out: &mut Vec<u8>, value: &str) {
    let len = u16::try_from(value.len()).expect("state name too long");
    out.extend_from_slice(&len.to_le_bytes());
    out.extend_from_slice(value.as_bytes());
}

fn bytes(out: &mut Vec<u8>, value: &[u8]) {
    let len = u32::try_from(value.len()).expect("chunk NBT payload exceeds u32");
    out.extend_from_slice(&len.to_le_bytes());
    out.extend_from_slice(value);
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
pub(crate) fn encode(chunk: &Chunk) -> Vec<u8> {
    let mut out = Vec::with_capacity(210_000);
    out.extend_from_slice(b"SWG6");
    let sections = chunk.sections();
    let min_y = i16::try_from(chunk.min_y()).expect("chunk floor");
    let section_count = u16::try_from(sections.sections.len()).expect("section count");
    out.extend_from_slice(&min_y.to_le_bytes());
    out.extend_from_slice(&section_count.to_le_bytes());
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
    let mut block_entities = chunk
        .get_block_entities()
        .into_iter()
        .filter_map(|entity| {
            let data = entity.save_custom_only();
            if data.is_empty() {
                return None;
            }
            let pos = entity.get_block_pos().0;
            Some((
                (
                    pos.x.rem_euclid(16) as u8,
                    pos.z.rem_euclid(16) as u8,
                    pos.y as i16,
                ),
                entity.get_block_state().get_block().key.to_string(),
                data,
            ))
        })
        .collect::<Vec<_>>();
    block_entities.sort_unstable_by_key(|(pos, ..)| *pos);
    out.extend_from_slice(
        &u16::try_from(block_entities.len())
            .expect("block entity count")
            .to_le_bytes(),
    );
    for ((x, z, y), block, data) in block_entities {
        out.extend_from_slice(&[x, z]);
        out.extend_from_slice(&y.to_le_bytes());
        string(&mut out, &block);
        let mut payload = Vec::new();
        data.write(&mut payload);
        bytes(&mut out, &payload);
    }
    let mut actors = chunk.structure_actors();
    actors.sort_by(|a, b| {
        (a.position.x.total_cmp(&b.position.x))
            .then(a.position.z.total_cmp(&b.position.z))
            .then(a.position.y.total_cmp(&b.position.y))
            .then_with(|| a.entity_type.key.cmp(&b.entity_type.key))
    });
    out.extend_from_slice(
        &u16::try_from(actors.len())
            .expect("structure actor count")
            .to_le_bytes(),
    );
    for actor in actors {
        string(&mut out, &actor.entity_type.key.to_string());
        for coordinate in [actor.position.x, actor.position.y, actor.position.z] {
            out.extend_from_slice(&coordinate.to_le_bytes());
        }
        out.extend_from_slice(&actor.yaw.to_le_bytes());
        bytes(&mut out, &actor.nbt);
    }
    out
}
