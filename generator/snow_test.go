package generator

import (
	"encoding/binary"
	"testing"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
)

func TestFillColumnSnowlogsPlants(t *testing.T) {
	const (
		snowyGrass = "minecraft:grass_block[snowy=true]"
		grass      = "minecraft:grass_block[snowy=false]"
		snow       = "minecraft:snow[layers=1]"
	)
	columns := []struct {
		ground, above string
		covered       bool
	}{
		{snowyGrass, "minecraft:short_grass", true},
		{snowyGrass, "minecraft:fern", true},
		{snowyGrass, "minecraft:poppy", true},
		{"minecraft:podzol[snowy=true]", "minecraft:brown_mushroom", true},
		{snowyGrass, "minecraft:tall_grass[half=lower]", false},
		{snowyGrass, snow, false},
		{snowyGrass, "minecraft:air", false},
		{grass, "minecraft:short_grass", false},
	}
	tr := conversionTranslator(t)
	// Section 7 ends at y 63, so the plants stand in the section above their ground.
	for _, y := range []int{63, 70} {
		sections := map[int][]uint16{}
		palette := []string{"minecraft:air"}
		put := func(x, y int, state string) {
			section, local := (y+64)/16, (y+64)%16
			if sections[section] == nil {
				sections[section] = make([]uint16, 4096)
			}
			sections[section][local*256+x] = uint16(len(palette))
			palette = append(palette, state)
		}
		for x, column := range columns {
			put(x, y, column.ground)
			put(x, y+1, column.above)
		}
		c := testChunk()
		if _, err := fillChunk(c, tr, blockColumnData(palette, sections)); err != nil {
			t.Fatal(err)
		}
		for x, column := range columns {
			want, ok := tr.lookup(column.above)
			if !ok {
				t.Fatalf("%v is not mapped", column.above)
			}
			wantBelow := tr.air
			if column.covered {
				want, wantBelow = tr.coveringSnow, want
			}
			got, gotBelow := c.Block(uint8(x), int16(y+1), 0, 0), c.Block(uint8(x), int16(y+1), 0, 1)
			if got != want || gotBelow != wantBelow {
				t.Errorf("y %v: %v on %v became %v and %v, want %v and %v", y, column.above, column.ground, got, gotBelow, want, wantBelow)
			}
		}
	}
	name, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(tr.coveringSnow)
	if name != "minecraft:snow_layer" || props["height"] != int32(0) || props["covered_bit"] != true && props["covered_bit"] != uint8(1) {
		t.Errorf("covering snow is %v %v", name, props)
	}
}

// blockColumnData encodes a plains column whose sections share a block palette. Sections without indices are air.
func blockColumnData(palette []string, sections map[int][]uint16) []byte {
	text := func(data []byte, s string) []byte {
		return append(binary.LittleEndian.AppendUint16(data, uint16(len(s))), s...)
	}
	data := append([]byte("SWG1"), 0xc0, 0xff, 24, 0)
	for section := range 24 {
		data = binary.LittleEndian.AppendUint16(data, uint16(len(palette)))
		for _, state := range palette {
			data = append(text(data, state), 0, 0, 0)
		}
		indices := sections[section]
		if indices == nil {
			indices = make([]uint16, 4096)
		}
		for _, index := range indices {
			data = binary.LittleEndian.AppendUint16(data, index)
		}
		data = text(binary.LittleEndian.AppendUint16(data, 1), "minecraft:plains")
		data = append(data, make([]byte, 128)...)
	}
	return data
}

func TestGeneratedPlantsAreSnowlogged(t *testing.T) {
	g, err := (Config{Workers: 2}).New(t.Context(), 42, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	tr := conversionTranslator(t)
	const icePlains, coldTaiga = 12, 30
	var cold []world.ChunkPos
	for _, corner := range [][2]int{{-8192, -8192}, {0, -8192}, {-8192, 0}, {0, 0}} {
		places, err := g.SurfaceBiomes(corner[0], corner[1], 64, 128, 128)
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range places {
			if id := b.EncodeBiome(); id == icePlains || id == coldTaiga {
				cold = append(cold, world.ChunkPos{int32(corner[0]/16 + i%128*4), int32(corner[1]/16 + i/128*4)})
			}
		}
	}
	if len(cold) == 0 {
		t.Fatal("found no cold biome")
	}
	covered, bare := 0, 0
	for i := 0; i < len(cold); i += max(1, len(cold)/24) {
		c := chunk.New(world.DefaultBlockRegistry, world.Overworld.Range())
		if err := g.Generate(t.Context(), cold[i], c); err != nil {
			t.Fatal(err)
		}
		for x := range uint8(16) {
			for z := range uint8(16) {
				y := c.HighestBlock(x, z)
				if top := c.Block(x, y, z, 0); top == tr.coveringSnow {
					if !tr.snowloggable[c.Block(x, y, z, 1)] {
						t.Fatalf("covering snow lies over %v", c.Block(x, y, z, 1))
					}
					covered++
				} else if biome := c.Biome(x, y, z); tr.snowloggable[top] && (biome == icePlains || biome == coldTaiga) {
					ground, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(c.Block(x, y-1, z, 0))
					t.Logf("bare plant in chunk %v at %v %v %v on %v %v", cold[i], x, y, z, ground, props)
					bare++
				}
			}
		}
	}
	t.Logf("%v cold places: %v plants covered, %v bare", len(cold), covered, bare)
	if covered == 0 || bare > covered/10 {
		t.Errorf("%v plants covered by snow and %v bare", covered, bare)
	}
}
