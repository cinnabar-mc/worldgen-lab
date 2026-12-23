package generator

import (
	"reflect"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func TestStateBlockEntities(t *testing.T) {
	tr := conversionTranslator(t)
	plant := func(name string, states map[string]any) map[string]any {
		return map[string]any{"id": "FlowerPot", "PlantBlock": map[string]any{"name": name, "states": states, "version": chunk.CurrentBlockVersion}}
	}
	for java, want := range map[string]map[string]any{
		"minecraft:lime_bed[facing=east,occupied=false,part=foot]": {"id": "Bed", "color": byte(5)},
		"minecraft:light_gray_wall_banner[facing=east]":            {"id": "Banner", "Base": int32(7), "Type": int32(0)},
		"minecraft:black_banner[rotation=0]":                       {"id": "Banner", "Base": int32(0), "Type": int32(0)},
		"minecraft:skeleton_skull[powered=false,rotation=6]":       {"id": "Skull", "SkullType": byte(255), "Rotation": float32(135)},
		"minecraft:dragon_wall_head[facing=east,powered=false]":    nil,
		"minecraft:flower_pot":                                     nil,
		"minecraft:stone":                                          nil,
		"minecraft:potted_poppy":                                   plant("minecraft:poppy", map[string]any{}),
		"minecraft:potted_dead_bush":                               plant("minecraft:deadbush", map[string]any{}),
		"minecraft:potted_flowering_azalea_bush":                   plant("minecraft:flowering_azalea", map[string]any{}),
		"minecraft:potted_cactus":                                  plant("minecraft:cactus", map[string]any{"age": int32(0)}),
		"minecraft:potted_spruce_sapling":                          plant("minecraft:spruce_sapling", map[string]any{"age_bit": byte(0)}),
		"minecraft:potted_bamboo":                                  plant("minecraft:bamboo", map[string]any{"age_bit": byte(0), "bamboo_leaf_size": "no_leaves", "bamboo_stalk_thickness": "thin"}),
		"minecraft:oxidized_copper_golem_statue[copper_golem_pose=sitting,facing=east,waterlogged=false]": {"id": "CopperGolemStatue", "Pose": int32(1)},
		"minecraft:waxed_copper_golem_statue[copper_golem_pose=star,facing=east,waterlogged=false]":       {"id": "CopperGolemStatue", "Pose": int32(3)},
	} {
		if got := tr.stateBlockEntity(java); !reflect.DeepEqual(got, want) {
			t.Errorf("%s has block entity %#v, want %#v", java, got, want)
		}
	}
}

func TestEveryPottedPlantIsMapped(t *testing.T) {
	tr := conversionTranslator(t)
	for java := range tr.table.Blocks {
		if len(java) > 17 && java[:17] == "minecraft:potted_" && tr.stateBlockEntity(java) == nil {
			t.Errorf("%s has no plant", java)
		}
	}
}

func TestConvertTemplateBlockEntities(t *testing.T) {
	compound := func(v any) map[string]any { return map[string]any{"id": v} }
	for _, test := range []struct {
		block      string
		java, want map[string]any
	}{
		{"minecraft:magenta_wall_banner", map[string]any{"patterns": []any{
			map[string]any{"color": "black", "pattern": "minecraft:triangle_top"},
			map[string]any{"color": "black", "pattern": "minecraft:triangle_bottom"},
		}}, map[string]any{"id": "Banner", "Patterns": []any{
			map[string]any{"Pattern": "tt", "Color": int32(0)}, map[string]any{"Pattern": "bt", "Color": int32(0)},
		}}},
		{"minecraft:brown_wall_banner", map[string]any{"patterns": []any{}}, nil},
		{"minecraft:white_wall_banner", map[string]any{"patterns": make([]any, 8)}, map[string]any{"id": "Banner", "Type": int32(1)}},
		{"minecraft:bee_nest", map[string]any{"bees": []any{
			map[string]any{"ticks_in_hive": int32(100), "min_ticks_in_hive": int32(600)},
			map[string]any{"ticks_in_hive": int32(700), "min_ticks_in_hive": int32(600)},
		}}, map[string]any{"id": "Beehive", "DragonflyResidents": []any{
			map[string]any{"Remaining": int32(500), "Nectar": byte(0)}, map[string]any{"Remaining": int32(0), "Nectar": byte(0)},
		}}},
		{"minecraft:brewing_stand", map[string]any{"Items": []any{map[string]any{
			"Slot": byte(2), "id": "minecraft:potion", "count": int32(1),
			"components": map[string]any{"minecraft:potion_contents": map[string]any{"potion": "minecraft:strong_healing"}},
		}}}, map[string]any{"id": "BrewingStand", "Items": []any{
			map[string]any{"Slot": byte(3), "Name": "minecraft:potion", "Damage": int16(22), "Count": byte(1), "WasPickedUp": byte(0)},
		}}},
		{"minecraft:furnace", map[string]any{"Items": []any{
			map[string]any{"Slot": byte(1), "id": "minecraft:wooden_shovel", "count": int32(1)},
			map[string]any{"Slot": byte(2), "id": "minecraft:deepslate", "count": int32(24)},
		}}, map[string]any{"id": "Furnace", "Items": []any{
			map[string]any{"Slot": byte(1), "Name": "minecraft:wooden_shovel", "Count": byte(1), "Damage": int16(0)},
			map[string]any{"Slot": byte(2), "Name": "minecraft:deepslate", "Count": byte(24), "Damage": int16(0)},
		}}},
		{"minecraft:chest", map[string]any{"Items": []any{map[string]any{
			"Slot": byte(10), "id": "minecraft:iron_axe", "count": int32(1), "components": map[string]any{"minecraft:enchantments": map[string]any{"minecraft:efficiency": int32(1)}},
		}}}, map[string]any{"id": "Chest", "Items": []any{map[string]any{
			"Slot": byte(10), "Name": "minecraft:iron_axe", "Count": byte(1), "Damage": int16(0),
			"tag": map[string]any{"ench": []any{map[string]any{"id": int16(15), "lvl": int16(1)}}},
		}}}},
		{"minecraft:trapped_chest", map[string]any{"Items": []any{map[string]any{
			"Slot": byte(11), "id": "minecraft:ender_pearl", "count": int32(1),
		}}}, map[string]any{"id": "Chest", "Items": []any{map[string]any{
			"Slot": byte(11), "Name": "minecraft:ender_pearl", "Count": byte(1), "Damage": int16(0),
		}}}},
		{"minecraft:dispenser", map[string]any{"Items": []any{map[string]any{
			"Slot": byte(4), "id": "minecraft:water_bucket", "count": int32(1),
		}}}, map[string]any{"id": "Dispenser", "Items": []any{map[string]any{
			"Slot": byte(4), "Name": "minecraft:water_bucket", "Count": byte(1), "Damage": int16(0),
		}}}},
		{"minecraft:comparator", map[string]any{"OutputSignal": int32(7)}, map[string]any{"id": "Comparator", "OutputSignal": int32(7)}},
		{"minecraft:vault", map[string]any{"config": map[string]any{
			"key_item": map[string]any{"id": "minecraft:ominous_trial_key", "count": int32(1)}, "loot_table": "minecraft:chests/trial_chambers/reward_ominous",
		}}, map[string]any{"id": "Vault", "config": map[string]any{
			"key_item": map[string]any{"Name": "minecraft:ominous_trial_key", "Count": byte(1), "Damage": int16(0)}, "loot_table": "loot_tables/chests/trial_chambers/reward_ominous.json",
		}}},
		{"minecraft:decorated_pot", map[string]any{"sherds": map[string]any{
			"back": compound("minecraft:flow_pottery_sherd"), "front": compound("minecraft:brick"),
		}}, map[string]any{"id": "DecoratedPot", "sherds": []any{
			"minecraft:flow_pottery_sherd", "minecraft:brick", "minecraft:brick", "minecraft:brick",
		}}},
		{"minecraft:oak_wall_sign", map[string]any{"front_text": map[string]any{"messages": []any{
			map[string]any{"text": ""}, map[string]any{"text": "<----"}, map[string]any{"text": "---->"}, map[string]any{"text": ""},
		}}}, map[string]any{
			"id":        "Sign",
			"FrontText": map[string]any{"Text": "\n<----\n---->", "SignTextColor": int32(-0x1000000)},
			"BackText":  map[string]any{"Text": "", "SignTextColor": int32(-0x1000000)},
		}},
	} {
		if got, ok := convertBlockEntity(test.block, test.java); ok != (test.want != nil) || ok && !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s = %#v, want %#v", test.block, got, test.want)
		}
	}
}

func TestStructuresKeepDecoration(t *testing.T) {
	endBanner := map[string]any{"id": "Banner", "Base": int32(13), "Type": int32(0), "Patterns": []any{
		map[string]any{"Pattern": "tt", "Color": int32(0)}, map[string]any{"Pattern": "bt", "Color": int32(0)},
	}}
	potion := func(slot byte) map[string]any {
		return map[string]any{"Slot": slot, "Name": "minecraft:potion", "Damage": int16(22), "Count": byte(1), "WasPickedUp": byte(0)}
	}
	generators := map[world.Dimension]*Generator{}
	for _, test := range []struct {
		name string
		dim  world.Dimension
		pos  cube.Pos
		want map[string]any
	}{
		{"village bed", world.Overworld, cube.Pos{611, 80, -305}, map[string]any{"id": "Bed", "color": byte(4)}},
		{"village flower pot", world.Overworld, cube.Pos{641, 73, -283}, map[string]any{"id": "FlowerPot", "PlantBlock": map[string]any{
			"name": "minecraft:dandelion", "states": map[string]any{}, "version": chunk.CurrentBlockVersion,
		}}},
		{"outpost banner", world.Overworld, cube.Pos{1248, 76, 2293}, map[string]any{"id": "Banner", "Base": int32(15), "Type": int32(1)}},
		{"ancient city skull", world.Overworld, cube.Pos{758, -50, -737}, map[string]any{"id": "Skull", "SkullType": byte(255), "Rotation": float32(45)}},
		{"bee nest", world.Overworld, cube.Pos{-620, 72, -423}, map[string]any{"id": "Beehive", "DragonflyResidents": []any{
			map[string]any{"Remaining": int32(24), "Nectar": byte(0)}, map[string]any{"Remaining": int32(69), "Nectar": byte(0)},
		}}},
		{"End city banner", world.End, cube.Pos{1670, 162, -1502}, endBanner},
		{"End ship brewing stand", world.End, cube.Pos{1650, 136, -1447}, map[string]any{"id": "BrewingStand", "Items": []any{potion(1), potion(3)}}},
	} {
		if generators[test.dim] == nil {
			generators[test.dim] = dimensionGenerator(t, test.dim)
		}
		column := generatedColumn(generators[test.dim], test.dim, world.ChunkPos{int32(test.pos.X() >> 4), int32(test.pos.Z() >> 4)})
		found := 0
		for _, b := range column.BlockEntities {
			if b.Pos != test.pos {
				continue
			}
			if found++; !reflect.DeepEqual(b.Data, test.want) {
				t.Errorf("%s = %#v, want %#v", test.name, b.Data, test.want)
			}
		}
		if found != 1 {
			t.Errorf("%s has %d block entities", test.name, found)
		}
	}
}
