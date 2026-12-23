package generator

import (
	"slices"
	"strconv"
	"strings"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/enchantment"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

// ominousBannerLayers tells ominous banners apart, as SteelMC drops the item name that marks them.
// Bedrock draws their pattern itself.
const ominousBannerLayers = 8

var dyes = []string{
	"white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray",
	"light_gray", "cyan", "purple", "blue", "brown", "green", "red", "black",
}

var pottedPlants = map[string]string{
	"azalea_bush":           "azalea",
	"bamboo":                "bamboo[age=0,leaves=none,stage=0]",
	"flowering_azalea_bush": "flowering_azalea",
}

var bannerPatterns = map[string]string{
	"minecraft:flower":          "flo",
	"minecraft:triangle_bottom": "bt",
	"minecraft:triangle_top":    "tt",
}

var potions = map[string]int16{
	"minecraft:strong_healing": 22,
	"minecraft:weakness":       34,
}

// stateBlockEntity returns the block entity of a Java state whose Bedrock block keeps that detail outside its state.
func (t *translator) stateBlockEntity(java string) map[string]any {
	name, _, _ := strings.Cut(strings.TrimPrefix(java, "minecraft:"), "[")
	if colour, ok := strings.CutSuffix(name, "_bed"); ok {
		if dye := slices.Index(dyes, colour); dye >= 0 {
			return map[string]any{"id": "Bed", "color": byte(dye)}
		}
	}
	if colour, ok := strings.CutSuffix(name, "_banner"); ok {
		if dye := slices.Index(dyes, strings.TrimSuffix(colour, "_wall")); dye >= 0 {
			return map[string]any{"id": "Banner", "Base": bannerColour(dye), "Type": int32(0)}
		}
	}
	if plant, ok := strings.CutPrefix(name, "potted_"); ok {
		if block := t.pottedPlant(plant); block != nil {
			return map[string]any{"id": "FlowerPot", "PlantBlock": block}
		}
	}
	if strings.HasSuffix(name, "copper_golem_statue") {
		_, after, _ := strings.Cut(java, "copper_golem_pose=")
		pose, _, _ := strings.Cut(after, ",")
		if index := slices.Index([]string{"standing", "sitting", "running", "star"}, pose); index >= 0 {
			return map[string]any{"id": "CopperGolemStatue", "Pose": int32(index)}
		}
	}
	if strings.HasSuffix(name, "_skull") || strings.HasSuffix(name, "_head") {
		_, after, _ := strings.Cut(java, "rotation=")
		if rotation, err := strconv.Atoi(strings.TrimRight(after, "]")); err == nil {
			return map[string]any{"id": "Skull", "SkullType": byte(255), "Rotation": float32(rotation) * 22.5}
		}
	}
	return nil
}

func (t *translator) pottedPlant(plant string) map[string]any {
	if renamed, ok := pottedPlants[plant]; ok {
		plant = renamed
	}
	java := "minecraft:" + plant
	if _, ok := t.table.Blocks[java]; !ok {
		java = ""
		for key := range t.table.Blocks {
			if strings.HasPrefix(key, "minecraft:"+plant+"[") && (java == "" || key < java) {
				java = key
			}
		}
	}
	name, props, ok := t.state(java)
	if !ok {
		return nil
	}
	states := make(map[string]any, len(props))
	for key, value := range props {
		if flag, ok := value.(bool); ok {
			value = byte(0)
			if flag {
				value = byte(1)
			}
		}
		states[key] = value
	}
	return map[string]any{"name": name, "states": states, "version": chunk.CurrentBlockVersion}
}

func bannerColour(dye int) int32 { return int32(len(dyes) - 1 - dye) }

func convertBanner(java map[string]any) (map[string]any, bool) {
	layers, _ := java["patterns"].([]any)
	if len(layers) == ominousBannerLayers {
		return map[string]any{"id": "Banner", "Type": int32(1)}, true
	}
	var patterns []any
	for _, layer := range layers {
		layer, _ := layer.(map[string]any)
		pattern, _ := layer["pattern"].(string)
		colour, _ := layer["color"].(string)
		id, known := bannerPatterns[pattern]
		dye := slices.Index(dyes, colour)
		if !known || dye < 0 {
			continue
		}
		patterns = append(patterns, map[string]any{"Pattern": id, "Color": bannerColour(dye)})
	}
	return map[string]any{"id": "Banner", "Patterns": patterns}, len(patterns) > 0
}

func convertBees(java map[string]any) (map[string]any, bool) {
	bees, _ := java["bees"].([]any)
	var residents []any
	for _, bee := range bees {
		bee, _ := bee.(map[string]any)
		ticks, _ := bee["ticks_in_hive"].(int32)
		stay, _ := bee["min_ticks_in_hive"].(int32)
		residents = append(residents, map[string]any{"Remaining": min(2400, max(0, stay-ticks)), "Nectar": byte(0)})
	}
	return map[string]any{"id": "Beehive", "DragonflyResidents": residents}, len(residents) > 0
}

func convertBrewingStand(java map[string]any) (map[string]any, bool) {
	stacks, _ := java["Items"].([]any)
	var items []any
	for _, stack := range stacks {
		stack, _ := stack.(map[string]any)
		slot, _ := stack["Slot"].(byte)
		name, _ := stack["id"].(string)
		components, _ := stack["components"].(map[string]any)
		contents, _ := components["minecraft:potion_contents"].(map[string]any)
		potion, _ := contents["potion"].(string)
		if id, ok := potions[potion]; ok && slot < 3 {
			items = append(items, map[string]any{"Slot": slot + 1, "Name": name, "Damage": id, "Count": byte(1), "WasPickedUp": byte(0)})
		}
	}
	return map[string]any{"id": "BrewingStand", "Items": items}, len(items) > 0
}

func convertTemplateInventory(java map[string]any) []any {
	stacks, _ := java["Items"].([]any)
	var items []any
	for _, raw := range stacks {
		stack, _ := raw.(map[string]any)
		slot, ok := stack["Slot"].(byte)
		if converted := convertTemplateItem(stack); ok && converted != nil {
			converted["Slot"] = slot
			items = append(items, converted)
		}
	}
	return items
}

func convertTemplateItem(java map[string]any) map[string]any {
	name, _ := java["id"].(string)
	count, _ := java["count"].(int32)
	if name == "" || count < 1 || count > 255 {
		return nil
	}
	stack := map[string]any{"Name": name, "Damage": int16(0), "Count": byte(count)}
	components, _ := java["components"].(map[string]any)
	enchantments, _ := components["minecraft:enchantments"].(map[string]any)
	if level, _ := enchantments["minecraft:efficiency"].(int32); level > 0 {
		if id, ok := item.EnchantmentID(enchantment.Efficiency); ok {
			stack["tag"] = map[string]any{"ench": []any{map[string]any{"id": int16(id), "lvl": int16(level)}}}
		}
	}
	return stack
}

func potSherds(java map[string]any) []any {
	sides, _ := java["sherds"].(map[string]any)
	if sides == nil {
		return nil
	}
	sherds := make([]any, 0, 4)
	for _, side := range []string{"back", "left", "right", "front"} {
		sherd, _ := sides[side].(map[string]any)
		id, _ := sherd["id"].(string)
		if id == "" {
			id = "minecraft:brick"
		}
		sherds = append(sherds, id)
	}
	return sherds
}

func signText(java map[string]any, side string) map[string]any {
	face, _ := java[side].(map[string]any)
	messages, _ := face["messages"].([]any)
	lines := make([]string, len(messages))
	for i, message := range messages {
		if plain, ok := message.(string); ok {
			lines[i] = plain
		} else if component, ok := message.(map[string]any); ok {
			lines[i], _ = component["text"].(string)
		}
	}
	return map[string]any{"Text": strings.TrimRight(strings.Join(lines, "\n"), "\n"), "SignTextColor": int32(-0x1000000)}
}
