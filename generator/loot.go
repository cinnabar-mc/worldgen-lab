package generator

import (
	"encoding/binary"
	"errors"
	"strings"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

// lootContainers maps the Java containers that structures fill from a loot
// table to their Bedrock block entity.
var lootContainers = map[string]string{
	"minecraft:barrel":                "Barrel",
	"minecraft:chest":                 "Chest",
	"minecraft:decorated_pot":         "DecoratedPot",
	"minecraft:dispenser":             "Dispenser",
	"minecraft:oxidized_copper_chest": "Chest",
	"minecraft:suspicious_gravel":     "BrushableBlock",
	"minecraft:suspicious_sand":       "BrushableBlock",
}

// lootTables holds the loot tables that Bedrock gives a different name.
var lootTables = map[string]string{
	"archaeology/desert_pyramid":     "entities/desert_pyramid_brushable_block",
	"archaeology/desert_well":        "entities/desert_well_brushable_block",
	"archaeology/ocean_ruin_cold":    "entities/cold_ocean_ruins_brushable_block",
	"archaeology/ocean_ruin_warm":    "entities/warm_ocean_ruins_brushable_block",
	"archaeology/trail_ruins_common": "entities/trail_ruins_brushable_block_common",
	"archaeology/trail_ruins_rare":   "entities/trail_ruins_brushable_block_rare",
	"chests/buried_treasure":         "chests/buriedtreasure",
	"chests/jungle_temple_dispenser": "chests/dispenser_trap",
	"chests/shipwreck_map":           "chests/shipwreck",
	"chests/shipwreck_supply":        "chests/shipwrecksupply",
	"chests/shipwreck_treasure":      "chests/shipwrecktreasure",
}

func lootTable(java string) string {
	table := strings.TrimPrefix(java, "minecraft:")
	if renamed, ok := lootTables[table]; ok {
		table = renamed
	}
	return "loot_tables/" + table + ".json"
}

// readLootContainers returns block entities that carry the name of their loot
// table and its seed instead of rolled items.
func (r *wireReader) readLootContainers(pos world.ChunkPos) ([]chunk.BlockEntity, error) {
	var containers []chunk.BlockEntity
	for range r.u16() {
		local := r.take(2)
		y := int16(r.u16())
		block, table, seed := r.text(), r.text(), r.take(8)
		if r.err != nil {
			return nil, r.err
		}
		if local[0] >= 16 || local[1] >= 16 || y < -64 || y > 319 || table == "" {
			return nil, errors.New("invalid Steel loot container")
		}
		id, ok := lootContainers[block]
		if !ok {
			continue
		}
		at := cube.Pos{int(pos[0])*16 + int(local[0]), int(y), int(pos[1])*16 + int(local[1])}
		containers = append(containers, chunk.BlockEntity{Pos: at, Data: map[string]any{
			"id": id, "LootTable": lootTable(table), "LootTableSeed": int32(binary.LittleEndian.Uint64(seed)),
		}})
	}
	return containers, nil
}
