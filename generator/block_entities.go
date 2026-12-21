package generator

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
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

// trialMobs holds the mob that each trial spawner configuration summons.
var trialMobs = map[string]struct {
	identifier string
	baby       byte
}{
	"baby_zombie":     {"minecraft:zombie", 1},
	"breeze":          {identifier: "minecraft:breeze"},
	"cave_spider":     {identifier: "minecraft:cave_spider"},
	"husk":            {identifier: "minecraft:husk"},
	"poison_skeleton": {identifier: "minecraft:bogged"},
	"silverfish":      {identifier: "minecraft:silverfish"},
	"skeleton":        {identifier: "minecraft:skeleton"},
	"slime":           {identifier: "minecraft:slime"},
	"spider":          {identifier: "minecraft:spider"},
	"stray":           {identifier: "minecraft:stray"},
	"zombie":          {identifier: "minecraft:zombie"},
}

func lootTable(java string) string {
	table := strings.TrimPrefix(java, "minecraft:")
	if renamed, ok := lootTables[table]; ok {
		table = renamed
	}
	return "loot_tables/" + table + ".json"
}

// readBlockEntities adds the block entities that structures and features place.
// Containers carry the name of their loot table and its seed instead of rolled items.
// They extend the data that the block's state already gave the column.
func (r *wireReader) readBlockEntities(pos world.ChunkPos, column *chunk.Column) error {
	fromState := make(map[cube.Pos]map[string]any, len(column.BlockEntities))
	for _, b := range column.BlockEntities {
		fromState[b.Pos] = b.Data
	}
	for range r.u16() {
		local := r.take(2)
		y := int(int16(r.u16()))
		block, payload := r.text(), r.take(int(r.u32()))
		if r.err != nil {
			return r.err
		}
		if local[0] >= 16 || local[1] >= 16 || y < column.Chunk.Range().Min() || y > column.Chunk.Range().Max() {
			return errors.New("invalid Steel block entity position")
		}
		java, err := decodeCompound(payload)
		if err != nil {
			return fmt.Errorf("decode Steel block entity %s: %w", block, err)
		}
		if data, ok := convertBlockEntity(block, java); ok {
			at := cube.Pos{int(pos[0])*16 + int(local[0]), y, int(pos[1])*16 + int(local[1])}
			if existing, ok := fromState[at]; ok {
				maps.Copy(existing, data)
				continue
			}
			column.BlockEntities = append(column.BlockEntities, chunk.BlockEntity{Pos: at, Data: data})
		}
	}
	return nil
}

func convertBlockEntity(block string, java map[string]any) (map[string]any, bool) {
	if id, ok := lootContainers[block]; ok {
		data := map[string]any{"id": id}
		if sherds := potSherds(java); sherds != nil {
			data["sherds"] = sherds
		}
		if table, _ := java["LootTable"].(string); table != "" {
			convertLoot(java, data)
		}
		return data, len(data) > 1
	}
	if strings.HasSuffix(block, "_banner") {
		return convertBanner(java)
	}
	if strings.HasSuffix(block, "_sign") {
		return map[string]any{"id": "Sign", "FrontText": signText(java, "front_text"), "BackText": signText(java, "back_text")}, true
	}
	if block == "minecraft:spawner" {
		spawn, _ := java["SpawnData"].(map[string]any)
		entity, _ := spawn["entity"].(map[string]any)
		id, _ := entity["id"].(string)
		return map[string]any{"id": "MobSpawner", "EntityIdentifier": id, "Delay": int16(20)}, id != ""
	}
	if block == "minecraft:trial_spawner" {
		config, _ := java["normal_config"].(string)
		mob, ok := trialMobs[path.Base(path.Dir(config))]
		return map[string]any{"id": "TrialSpawner", "EntityIdentifier": mob.identifier, "IsBaby": mob.baby, "normal_config": config}, ok
	}
	if block == "minecraft:bee_nest" {
		return convertBees(java)
	}
	if block == "minecraft:brewing_stand" {
		return convertBrewingStand(java)
	}
	if block == "minecraft:end_gateway" {
		exit, ok := java["exit_portal"].([3]int32)
		return map[string]any{"id": "EndGateway", "ExitPortal": exit[:], "Age": int32(0)}, ok
	}
	return nil, false
}

func decodeCompound(payload []byte) (map[string]any, error) {
	data := map[string]any{}
	err := nbt.UnmarshalEncoding(append([]byte{10, 0, 0}, payload...), &data, nbt.BigEndian)
	return data, err
}
