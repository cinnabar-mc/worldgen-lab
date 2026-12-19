package generator

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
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

// structureActors maps the Java entities that overworld structures place to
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
	"minecraft:drowned":         {identifier: "minecraft:drowned"},
	"minecraft:elder_guardian":  {identifier: "minecraft:elder_guardian"},
	"minecraft:evoker":          {identifier: "minecraft:evocation_illager"},
	"minecraft:horse":           {"minecraft:horse", convertHorse},
	"minecraft:iron_golem":      {identifier: "minecraft:iron_golem"},
	"minecraft:pig":             {identifier: "minecraft:pig"},
	"minecraft:sheep":           {"minecraft:sheep", convertSheep},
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

func convertSheep(java, bedrock map[string]any) {
	colour, _ := java["Color"].(byte)
	bedrock["Color"] = colour
}

func convertVillager(java, bedrock map[string]any) {
	data, _ := java["VillagerData"].(map[string]any)
	profession, _ := data["profession"].(string)
	biome, _ := data["type"].(string)
	bedrock["Variant"], bedrock["MarkVariant"] = villagerProfessions[profession], villagerBiomes[biome]
	bedrock["SkinID"] = rand.Int32N(villagerSkins)
}

func (r *wireReader) readActors(pos world.ChunkPos) ([]chunk.Entity, error) {
	count := int(r.u16())
	var actors []chunk.Entity
	for range count {
		name := r.text()
		var at [3]float64
		for i := range at {
			at[i] = math.Float64frombits(r.u64())
		}
		yaw := math.Float32frombits(r.u32())
		data := r.take(int(r.u32()))
		if r.err != nil {
			return nil, r.err
		}
		if !(math.Floor(at[0]/16) == float64(pos[0]) && math.Floor(at[2]/16) == float64(pos[1]) && at[1] >= -64 && at[1] < 320) {
			return nil, errors.New("invalid Steel structure actor position")
		}
		kind, ok := structureActors[name]
		if !ok {
			continue
		}
		java := map[string]any{}
		if err := nbt.UnmarshalEncoding(append([]byte{10, 0, 0}, data...), &java, nbt.BigEndian); err != nil {
			return nil, fmt.Errorf("decode Steel structure actor %s: %w", strings.TrimPrefix(name, "minecraft:"), err)
		}
		bedrock := map[string]any{
			"identifier": kind.identifier,
			"Pos":        []float32{float32(at[0]), float32(at[1]), float32(at[2])},
			"Yaw":        yaw,
			"Persistent": byte(1),
		}
		if age, _ := java["Age"].(int32); age < 0 {
			bedrock["Age"], bedrock["IsBaby"] = age, byte(1)
		}
		if kind.convert != nil {
			kind.convert(java, bedrock)
		}
		actors = append(actors, chunk.Entity{ID: rand.Int64(), Data: bedrock})
	}
	return actors, nil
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
