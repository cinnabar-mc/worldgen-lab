package generator

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

var villagerProfessions = map[string]int32{
	"minecraft:none": 0, "minecraft:farmer": 1, "minecraft:fisherman": 2, "minecraft:shepherd": 3, "minecraft:fletcher": 4,
	"minecraft:librarian": 5, "minecraft:cartographer": 6, "minecraft:cleric": 7, "minecraft:armorer": 8, "minecraft:weaponsmith": 9,
	"minecraft:toolsmith": 10, "minecraft:butcher": 11, "minecraft:leatherworker": 12, "minecraft:mason": 13, "minecraft:nitwit": 14,
}

var villagerBiomes = map[string]int32{
	"minecraft:plains": 0, "minecraft:desert": 1, "minecraft:jungle": 2, "minecraft:savanna": 3, "minecraft:snow": 4,
	"minecraft:swamp": 5, "minecraft:taiga": 6,
}

var catVariants = map[string]int32{
	"minecraft:white": 0, "minecraft:black": 1, "minecraft:red": 2, "minecraft:siamese": 3, "minecraft:british_shorthair": 4,
	"minecraft:calico": 5, "minecraft:persian": 6, "minecraft:ragdoll": 7, "minecraft:tabby": 8, "minecraft:all_black": 9,
	"minecraft:jellie": 10,
}

const villagerSkins = 6

// structureActors maps the Java entities that structures place to
// the Bedrock identifier they are saved under and the conversion of their own
// data. Entities missing here are not generated.
var structureActors = map[string]struct {
	identifier string
	convert    func(java, bedrock map[string]any)
}{
	"minecraft:allay":           {identifier: "minecraft:allay"},
	"minecraft:camel":           {identifier: "minecraft:camel"},
	"minecraft:cat":             {"minecraft:cat", convertCat},
	"minecraft:chest_minecart":  {"minecraft:chest_minecart", convertLoot},
	"minecraft:cow":             {identifier: "minecraft:cow"},
	"minecraft:cushion":         {"minecraft:cushion", convertCushion},
	"minecraft:drowned":         {identifier: "minecraft:drowned"},
	"minecraft:elder_guardian":  {identifier: "minecraft:elder_guardian"},
	"minecraft:evoker":          {identifier: "minecraft:evocation_illager"},
	"minecraft:hoglin":          {"minecraft:hoglin", convertHoglin},
	"minecraft:horse":           {"minecraft:horse", convertHorse},
	"minecraft:iron_golem":      {identifier: "minecraft:iron_golem"},
	"minecraft:pig":             {identifier: "minecraft:pig"},
	"minecraft:piglin":          {"minecraft:piglin", convertPiglin},
	"minecraft:piglin_brute":    {identifier: "minecraft:piglin_brute"},
	"minecraft:pillager":        {"minecraft:pillager", convertPillager},
	"minecraft:sheep":           {"minecraft:sheep", convertSheep},
	"minecraft:shulker":         {identifier: "minecraft:shulker"},
	"minecraft:villager":        {"minecraft:villager_v2", convertVillager},
	"minecraft:vindicator":      {identifier: "minecraft:vindicator"},
	"minecraft:witch":           {identifier: "minecraft:witch"},
	"minecraft:zombie_villager": {"minecraft:zombie_villager_v2", convertVillager},
}

func convertCat(java, bedrock map[string]any) {
	name, _ := java["variant"].(string)
	if variant, ok := catVariants[name]; ok {
		bedrock["Variant"] = variant
	}
}

func convertCushion(java, bedrock map[string]any) {
	name, _ := java["color"].(string)
	bedrock["Variant"] = int32(15)
	for _, colour := range item.Colours() {
		if colour.String() == name {
			bedrock["Variant"] = 15 - int32(colour.Uint8())
		}
	}
}

func convertLoot(java, bedrock map[string]any) {
	table, _ := java["LootTable"].(string)
	seed, _ := java["LootTableSeed"].(int64)
	bedrock["LootTable"], bedrock["LootTableSeed"] = lootTable(table), int32(seed)
}

func convertHorse(java, bedrock map[string]any) {
	variant, _ := java["Variant"].(int32)
	bedrock["Variant"], bedrock["MarkVariant"] = variant&0xff, variant>>8&0xff
	health := float32(15 + rand.IntN(16))
	bedrock["Attributes"] = []any{
		attribute("minecraft:health", health),
		attribute("minecraft:movement", .1125+rand.Float32()*.225),
		attribute("minecraft:horse.jump_strength", .4+rand.Float32()*.6),
	}
}

func attribute(name string, value float32) map[string]any {
	return map[string]any{"Name": name, "Base": value, "Current": value, "Max": value, "DefaultMax": value}
}

// convertHoglin keeps the hoglins of bastion remnants safe from their piglins.
func convertHoglin(_, bedrock map[string]any) { bedrock["CannotBeHunted"] = byte(1) }

func convertPiglin(java, bedrock map[string]any) {
	bedrock["CannotHunt"] = byte(1)
	if baby, _ := java["IsBaby"].(byte); baby != 0 {
		bedrock["IsBaby"], bedrock["Age"] = baby, int32(-24000)
	}
	equipment, _ := java["equipment"].(map[string]any)
	hand, _ := equipment["mainhand"].(map[string]any)
	if name, ok := hand["id"].(string); ok {
		bedrock["Mainhand"] = []any{map[string]any{"Name": name, "Count": byte(1), "Damage": int16(0)}}
	}
}

func convertPillager(java, bedrock map[string]any) {
	bedrock["Mainhand"] = []any{map[string]any{"Name": "minecraft:crossbow", "Count": byte(1), "Damage": int16(0)}}
	if java["PatrolLeader"] == byte(1) {
		bedrock["Variant"] = int32(1)
		bedrock["definitions"] = []string{"+minecraft:pillager", "+minecraft:ranged_attack", "+minecraft:illager_squad_captain"}
	}
}

func convertSheep(java, bedrock map[string]any) {
	colour, _ := java["Color"].(byte)
	bedrock["Color"] = colour
}

func convertVillager(java, bedrock map[string]any) {
	data, _ := java["VillagerData"].(map[string]any)
	profession, _ := data["profession"].(string)
	biome, _ := data["type"].(string)
	bedrock["Variant"], bedrock["MarkVariant"] = villagerProfessions[profession], villagerBiomes[biome]
	if profession == "minecraft:cleric" {
		// Only igloos place clerics. Bedrock Edition has snowy villagers of any profession there.
		bedrock["Variant"], bedrock["MarkVariant"] = 1+rand.Int32N(14), villagerBiomes["minecraft:snow"]
	}
	bedrock["SkinID"] = rand.Int32N(villagerSkins)
}

func (r *wireReader) readActors(pos world.ChunkPos, column *chunk.Column) error {
	count, limits := int(r.u16()), column.Chunk.Range()
	for range count {
		name := r.text()
		var at [3]float64
		for i := range at {
			at[i] = math.Float64frombits(r.u64())
		}
		yaw := math.Float32frombits(r.u32())
		data := r.take(int(r.u32()))
		if r.err != nil {
			return r.err
		}
		if !(math.Floor(at[0]/16) == float64(pos[0]) && math.Floor(at[2]/16) == float64(pos[1]) && at[1] >= float64(limits[0]) && at[1] < float64(limits[1]+1)) {
			return errors.New("invalid Steel structure actor position")
		}
		kind, ok := structureActors[name]
		if !ok && name != "minecraft:item_frame" {
			continue
		}
		java, err := decodeCompound(data)
		if err != nil {
			return fmt.Errorf("decode Steel structure actor %s: %w", strings.TrimPrefix(name, "minecraft:"), err)
		}
		if name == "minecraft:item_frame" {
			placeItemFrame(column, cube.Pos{int(math.Floor(at[0])), int(math.Floor(at[1])), int(math.Floor(at[2]))}, java)
			continue
		}
		bedrock := map[string]any{
			"identifier": kind.identifier,
			"Pos":        []float32{float32(at[0]), float32(at[1]), float32(at[2])},
			"Yaw":        yaw,
			"Persistent": byte(1),
		}
		if surface, ok := java["Surface"].(byte); ok {
			bedrock["Surface"] = surface
		}
		if age, _ := java["Age"].(int32); age < 0 {
			bedrock["Age"], bedrock["IsBaby"] = age, byte(1)
		}
		if kind.convert != nil {
			kind.convert(java, bedrock)
		}
		column.Entities = append(column.Entities, chunk.Entity{ID: rand.Int64(), Data: bedrock})
	}
	return nil
}

// placeItemFrame places the block that holds the elytra of an end ship, which is
// an entity in Java.
func placeItemFrame(column *chunk.Column, pos cube.Pos, java map[string]any) {
	facing, _ := java["Facing"].(byte)
	data, _ := java["Item"].(map[string]any)
	name, _ := data["id"].(string)
	it, ok := world.ItemByName(name, 0)
	registry, finalized := column.Chunk.BlockRegistry().(world.BlockRegistry)
	if !ok || !finalized || facing > 5 {
		return
	}
	frame := block.ItemFrame{Facing: cube.Face(facing).Opposite(), Item: item.NewStack(it, 1), DropChance: 1}
	column.Chunk.SetBlock(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), 0, registry.BlockRuntimeID(frame))
	column.BlockEntities = append(column.BlockEntities, chunk.BlockEntity{Pos: pos, Data: frame.EncodeNBT()})
}

func (r *wireReader) u32() uint32 {
	v := r.take(4)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v)
}

func (r *wireReader) u64() uint64 {
	v := r.take(8)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint64(v)
}
