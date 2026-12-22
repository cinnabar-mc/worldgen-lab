use crate::encoding::string;
use rustc_hash::FxHashMap;
use steel_core::worldgen::{ChunkGenerator, ChunkGeneratorType};

/// The quart height at which land and sea have the biome of their surface.
const SEA_LEVEL: i32 = 64 >> 2;

/// Returns a palette of names and an x-fastest index for each of `width` by
/// `length` places, `step` blocks apart.
pub(crate) fn surface(
    generator: &ChunkGeneratorType,
    x: i32,
    z: i32,
    step: i32,
    width: i32,
    length: i32,
) -> Vec<u8> {
    let mut palette = Vec::new();
    let mut lookup = FxHashMap::default();
    let mut indices = Vec::with_capacity((width * length) as usize);
    for row in 0..length {
        for column in 0..width {
            let biome =
                generator.noise_biome((x + column * step) >> 2, SEA_LEVEL, (z + row * step) >> 2);
            let name = biome.key.to_string();
            let next = lookup.len() as u16;
            indices.push(*lookup.entry(name.clone()).or_insert_with(|| {
                palette.push(name);
                next
            }));
        }
    }
    let mut out = (palette.len() as u16).to_le_bytes().to_vec();
    for name in palette {
        string(&mut out, &name);
    }
    for index in indices {
        out.extend_from_slice(&index.to_le_bytes());
    }
    out
}
