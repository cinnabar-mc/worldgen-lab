package generator

import (
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

// snowloggable holds the Java names of the plants that share their block with snow in Bedrock Edition.
var snowloggable = []string{
	"short_grass", "fern", "short_dry_grass", "tall_dry_grass", "bush", "firefly_bush", "dandelion", "poppy",
	"cornflower", "allium", "azure_bluet", "blue_orchid", "golden_dandelion", "red_tulip", "white_tulip",
	"orange_tulip", "pink_tulip", "oxeye_daisy", "lily_of_the_valley", "wither_rose", "torchflower",
	"open_eyeblossom", "closed_eyeblossom", "brown_mushroom", "red_mushroom",
}

// learnSnowloggable finds the runtime IDs of the snowloggable plants and of the snow that covers them.
func (t *translator) learnSnowloggable() {
	snow, props, ok := t.state("minecraft:snow[layers=1]")
	if !ok {
		return
	}
	if _, ok = props["covered_bit"].(bool); ok {
		props["covered_bit"] = true
	} else {
		props["covered_bit"] = uint8(1)
	}
	if t.coveringSnow, ok = t.registry.StateToRuntimeID(snow, props); !ok {
		return
	}
	t.snowloggable = make(map[uint32]bool, len(snowloggable))
	for _, name := range snowloggable {
		if id, ok := t.lookup("minecraft:" + name); ok {
			t.snowloggable[id] = true
		}
	}
}

// snowlog covers the plants that stand on snowy ground with a layer of snow. Java Edition leaves them bare.
func (t *translator) snowlog(c *chunk.Chunk, snowyGround []cube.Pos) {
	for _, ground := range snowyGround {
		x, y, z := uint8(ground[0]), int16(ground[1]+1), uint8(ground[2])
		if int(y) > c.Range().Max() {
			continue
		}
		if plant := c.Block(x, y, z, 0); t.snowloggable[plant] {
			c.SetBlock(x, y, z, 0, t.coveringSnow)
			c.SetBlock(x, y, z, 1, plant)
		}
	}
}
