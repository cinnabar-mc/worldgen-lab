package generator

import (
	"encoding/binary"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
)

// biomeSection describes one section of a prepared native bridge stream.
type biomeSection struct {
	palette []string
	indices [64]uint16
}

// conversionTranslator prepares the real mapping table without starting native generation.
func conversionTranslator(t testing.TB) *translator {
	t.Helper()
	world.DefaultBlockRegistry.Finalize()
	table, err := loadTable()
	if err != nil {
		t.Fatal(err)
	}
	tr, err := newTranslator(world.DefaultBlockRegistry, table, slog.New(slog.NewTextHandler(io.Discard, nil)), new(atomic.Uint64), new(atomic.Uint64))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// biomeColumnData encodes air blocks and the supplied biome sections, returning biome index offsets.
func biomeColumnData(sections [24]biomeSection) ([]byte, [24]int) {
	data := append([]byte("SWG1"), 0xc0, 0xff, 24, 0)
	var offsets [24]int
	for section, biomes := range sections {
		data = binary.LittleEndian.AppendUint16(data, 1)
		data = binary.LittleEndian.AppendUint16(data, uint16(len("minecraft:air")))
		data = append(data, "minecraft:air"...)
		data = append(data, 0, 0, 0) // Empty default state and no flags.
		data = append(data, make([]byte, 8192)...)
		data = binary.LittleEndian.AppendUint16(data, uint16(len(biomes.palette)))
		for _, name := range biomes.palette {
			data = binary.LittleEndian.AppendUint16(data, uint16(len(name)))
			data = append(data, name...)
		}
		offsets[section] = len(data)
		for _, index := range biomes.indices {
			data = binary.LittleEndian.AppendUint16(data, index)
		}
	}
	return data, offsets
}

// conversionSections covers uniform, duplicate, zero and mixed translated biome values.
func conversionSections(kind string) [24]biomeSection {
	var sections [24]biomeSection
	for section := range sections {
		palette := []string{"minecraft:plains"}
		if kind == "zero" {
			palette = []string{"minecraft:ocean"}
		} else if kind == "duplicate" || kind == "selected" || kind == "mixed" {
			palette = []string{"minecraft:plains", "minecraft:plains", "minecraft:desert", "minecraft:ocean"}
		}
		sections[section].palette = palette
		for cell := range sections[section].indices {
			switch kind {
			case "selected":
				sections[section].indices[cell] = 2
			case "duplicate":
				sections[section].indices[cell] = uint16(cell % 2)
			case "mixed":
				sections[section].indices[cell] = uint16((section + cell) % 4)
			}
		}
	}
	return sections
}

// TestFillChunkBiomes checks every block position, including all negative-height sections.
func TestFillChunkBiomes(t *testing.T) {
	tr := conversionTranslator(t)
	for _, kind := range []string{"uniform", "zero", "duplicate", "selected", "mixed"} {
		t.Run(kind, func(t *testing.T) {
			sections := conversionSections(kind)
			data, _ := biomeColumnData(sections)
			c := testChunk()
			// Conversion must also replace existing biome values, including when the new ID is zero.
			c.SetBiome(0, -64, 0, 99)
			fallback, err := fillChunk(c, tr, data)
			if err != nil || fallback != 0 {
				t.Fatalf("fillChunk: fallback=%d, error=%v", fallback, err)
			}
			for y := -64; y < 320; y++ {
				for z := 0; z < 16; z++ {
					for x := 0; x < 16; x++ {
						section := sections[(y+64)/16]
						cell := ((y+64)%16/4)*16 + (z/4)*4 + x/4
						want := tr.table.Biomes[section.palette[section.indices[cell]]]
						if got := c.Biome(uint8(x), int16(y), uint8(z)); got != want {
							t.Fatalf("(%d,%d,%d): got %d, want %d", x, y, z, got, want)
						}
					}
				}
			}
			c.SetBiome(0, -64, 0, 99)
			if got := c.Biome(1, -64, 0); got != tr.table.Biomes[sections[0].palette[sections[0].indices[0]]] {
				t.Fatalf("mutation changed another block: got %d", got)
			}
			if got := c.Biome(0, -48, 0); got != tr.table.Biomes[sections[1].palette[sections[1].indices[0]]] {
				t.Fatalf("mutation changed another section: got %d", got)
			}
		})
	}
}

// TestFillChunkInvalidBiomeIndices checks early and late errors before a uniform section can be installed.
func TestFillChunkInvalidBiomeIndices(t *testing.T) {
	tr := conversionTranslator(t)
	for _, kind := range []string{"uniform", "zero", "duplicate", "mixed"} {
		for _, section := range []int{0, 23} {
			for _, cell := range []int{0, 63} {
				sections := conversionSections(kind)
				data, offsets := biomeColumnData(sections)
				binary.LittleEndian.PutUint16(data[offsets[section]+cell*2:], uint16(len(sections[section].palette)))
				if _, err := fillChunk(testChunk(), tr, data); err == nil || !strings.Contains(err.Error(), "invalid Steel biome index") {
					t.Fatalf("%s section=%d cell=%d: got %v", kind, section, cell, err)
				}
			}
		}
	}
}

// TestFillChunkTruncatedBiomeIndices checks that a short index stream cannot take the uniform path.
func TestFillChunkTruncatedBiomeIndices(t *testing.T) {
	tr := conversionTranslator(t)
	data, offsets := biomeColumnData(conversionSections("duplicate"))
	for _, section := range []int{0, 23} {
		for _, length := range []int{0, 1, 2, 126, 127} {
			if _, err := fillChunk(testChunk(), tr, data[:offsets[section]+length]); err == nil || !strings.Contains(err.Error(), "truncated Steel chunk") {
				t.Fatalf("section=%d bytes=%d: got %v", section, length, err)
			}
		}
	}
}

// conversionBiomePalette returns up to 64 mapped biome entries, including aliases if needed.
func conversionBiomePalette(tr *translator) []string {
	names := make([]string, 0, len(tr.table.Biomes))
	for name := range tr.table.Biomes {
		names = append(names, name)
	}
	slices.Sort(names)
	var palette []string
	seen := make(map[uint32]bool)
	for _, name := range names {
		id := tr.table.Biomes[name]
		if !seen[id] {
			palette = append(palette, name)
			seen[id] = true
		}
		if len(palette) == 64 {
			break
		}
	}
	// Different Java palette entries may map to the same Bedrock biome ID.
	for len(palette) > 0 && len(palette) < 64 {
		palette = append(palette, palette[0])
	}
	return palette
}

// TestFillChunkRandomBiomes compares a prepared varied column with scalar assignment at every block.
func TestFillChunkRandomBiomes(t *testing.T) {
	tr := conversionTranslator(t)
	palette := conversionBiomePalette(tr)
	if len(palette) != 64 {
		t.Fatalf("need 64 mapped entries, got %d", len(palette))
	}
	rng := rand.New(rand.NewPCG(123, 456))
	var sections [24]biomeSection
	want := testChunk()
	counts := []int{1, 2, 3, 4, 5, 8, 9, 16, 17, 32, 33, 64}
	for section := range sections {
		count := counts[section%len(counts)]
		sections[section].palette = palette[:count]
		for cell, index := range rng.Perm(64) {
			sections[section].indices[cell] = uint16(index % count)
		}
		for y := 0; y < 16; y++ {
			for z := 0; z < 16; z++ {
				for x := 0; x < 16; x++ {
					cell := y/4*16 + z/4*4 + x/4
					name := sections[section].palette[sections[section].indices[cell]]
					want.SetBiome(uint8(x), int16(-64+section*16+y), uint8(z), tr.table.Biomes[name])
				}
			}
		}
	}
	data, _ := biomeColumnData(sections)
	c := testChunk()
	if _, err := fillChunk(c, tr, data); err != nil {
		t.Fatal(err)
	}
	if chunkHash(c) != chunkHash(want) {
		t.Fatal("randomized conversion differs from scalar reference")
	}
}

// BenchmarkFillChunk measures complete Go conversion of prepared columns, excluding native generation.
func BenchmarkFillChunk(b *testing.B) {
	tr := conversionTranslator(b)
	for _, kind := range []string{"uniform", "zero", "duplicate", "mixed"} {
		b.Run(kind, func(b *testing.B) {
			data, _ := biomeColumnData(conversionSections(kind))
			benchmarkFillChunk(b, tr, data)
		})
	}
	b.Run("varied", func(b *testing.B) {
		palette := conversionBiomePalette(tr)
		if len(palette) != 64 {
			b.Fatal("need 64 mapped biome entries")
		}
		rng := rand.New(rand.NewPCG(123, 456))
		var sections [24]biomeSection
		for section := range sections {
			sections[section].palette = palette
			for cell, index := range rng.Perm(64) {
				sections[section].indices[cell] = uint16(index)
			}
		}
		data, _ := biomeColumnData(sections)
		benchmarkFillChunk(b, tr, data)
	})
}

// BenchmarkFillGeneratedChunk converts a prepared native column; native generation is outside the timer.
func BenchmarkFillGeneratedChunk(b *testing.B) {
	g := testGenerator(b, 42)
	tr, err := g.translator(world.DefaultBlockRegistry)
	if err != nil {
		b.Fatal(err)
	}
	data, err := g.native.generate(b.Context(), 0, 0)
	if err != nil {
		b.Fatal(err)
	}
	defer data.free()
	benchmarkFillChunk(b, tr, data.bytes())
}

// benchmarkFillChunk measures fresh-column allocation and conversion using already prepared bytes.
func benchmarkFillChunk(b *testing.B, tr *translator, data []byte) {
	var c *chunk.Chunk
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		c = testChunk()
		if _, err := fillChunk(c, tr, data); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(chunk.EncodeBiomes(c, chunk.NetworkEncoding))), "biome-B/column")
}

func fillChunk(c *chunk.Chunk, t *translator, data []byte) (uint64, error) {
	return fillColumn(world.ChunkPos{}, &chunk.Column{Chunk: c}, t, data)
}

func appendCompound(t *testing.T, data []byte, java map[string]any) []byte {
	payload, err := nbt.MarshalEncoding(java, nbt.BigEndian)
	if err != nil {
		t.Fatal(err)
	}
	data = binary.LittleEndian.AppendUint32(data, uint32(len(payload)-3))
	return append(data, payload[3:]...)
}

func TestHopperTranslationPreservesLock(t *testing.T) {
	tr := conversionTranslator(t)
	for _, test := range []struct {
		state  string
		locked bool
	}{
		{"minecraft:hopper[enabled=true,facing=down]", false},
		{"minecraft:hopper[enabled=false,facing=down]", true},
	} {
		id, ok := tr.lookup(test.state)
		name, props, _ := tr.registry.RuntimeIDToState(id)
		if !ok || name != "minecraft:hopper" || props["toggle_bit"] != test.locked {
			t.Errorf("%s mapped to %v %v, want hopper with toggle_bit=%v", test.state, name, props, test.locked)
		}
	}
}

func TestFillColumnDecodesBlockEntities(t *testing.T) {
	data, _ := biomeColumnData(conversionSections("uniform"))
	data[3] = '6'
	loot := map[string]any{"LootTable": "minecraft:chests/shipwreck_supply", "LootTableSeed": int64(28723)}
	entities := []struct {
		block string
		java  map[string]any
	}{
		{"minecraft:chest", loot},
		{"minecraft:vault", loot},
		{"minecraft:barrel", loot},
		{"minecraft:chest", map[string]any{"Items": []any{}}},
		{"minecraft:spawner", map[string]any{"SpawnData": map[string]any{"entity": map[string]any{"id": "minecraft:blaze"}}, "Delay": int16(0), "SpawnCount": int16(4)}},
		{"minecraft:end_gateway", map[string]any{"exit_portal": [3]int32{100, 50, 0}, "ExactTeleport": byte(1)}},
		{"minecraft:trial_spawner", map[string]any{"normal_config": "minecraft:trial_chamber/small_melee/baby_zombie/normal", "ominous_config": "minecraft:trial_chamber/small_melee/baby_zombie/ominous"}},
	}
	data = binary.LittleEndian.AppendUint16(data, uint16(len(entities)))
	for i, e := range entities {
		data = append(data, 9, byte(i))
		data = binary.LittleEndian.AppendUint16(data, 53)
		data = binary.LittleEndian.AppendUint16(data, uint16(len(e.block)))
		data = append(data, e.block...)
		data = appendCompound(t, data, e.java)
	}
	truncated := data[:len(data)-1]
	data = binary.LittleEndian.AppendUint16(data, 0)
	tr := conversionTranslator(t)
	column := &chunk.Column{Chunk: testChunk()}
	pos := world.ChunkPos{-92, -28}
	if _, err := fillColumn(pos, column, tr, data); err != nil {
		t.Fatal(err)
	}
	const table = "loot_tables/chests/shipwrecksupply.json"
	want := []chunk.BlockEntity{
		{Pos: cube.Pos{-1463, 53, -448}, Data: map[string]any{"id": "Chest", "LootTable": table, "LootTableSeed": int32(28723)}},
		{Pos: cube.Pos{-1463, 53, -446}, Data: map[string]any{"id": "Barrel", "LootTable": table, "LootTableSeed": int32(28723)}},
		{Pos: cube.Pos{-1463, 53, -444}, Data: map[string]any{"id": "MobSpawner", "EntityIdentifier": "minecraft:blaze", "Delay": int16(0), "SpawnCount": int16(4)}},
		{Pos: cube.Pos{-1463, 53, -443}, Data: map[string]any{"id": "EndGateway", "ExitPortal": []int32{100, 50, 0}, "Age": int32(0)}},
		{Pos: cube.Pos{-1463, 53, -442}, Data: map[string]any{"id": "TrialSpawner", "EntityIdentifier": "minecraft:zombie", "IsBaby": byte(1), "normal_config": "minecraft:trial_chamber/small_melee/baby_zombie/normal", "ominous_config": "minecraft:trial_chamber/small_melee/baby_zombie/ominous"}},
	}
	if !reflect.DeepEqual(column.BlockEntities, want) {
		t.Fatalf("decoded block entities = %v, want %v", column.BlockEntities, want)
	}
	if _, err := fillColumn(pos, &chunk.Column{Chunk: testChunk()}, tr, truncated); err == nil {
		t.Error("accepted a truncated block entity")
	}
}

func TestFillColumnDecodesStructureActors(t *testing.T) {
	data, _ := biomeColumnData(conversionSections("uniform"))
	data[3] = '6'
	data = binary.LittleEndian.AppendUint16(data, 0)
	data = binary.LittleEndian.AppendUint16(data, 10)
	actor := func(name string, x, y, z float64, yaw float32, java map[string]any) {
		data = binary.LittleEndian.AppendUint16(data, uint16(len(name)))
		data = append(data, name...)
		for _, v := range [...]float64{x, y, z} {
			data = binary.LittleEndian.AppendUint64(data, math.Float64bits(v))
		}
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(yaw))
		data = appendCompound(t, data, java)
	}
	actor("minecraft:villager", -16.5, 75, 64.5, 90, map[string]any{
		"Age":          int32(-21359),
		"VillagerData": map[string]any{"level": int32(1), "profession": "minecraft:nitwit", "type": "minecraft:taiga"},
	})
	actor("minecraft:zombie_villager", -17, 75, 65, 0, map[string]any{
		"VillagerData": map[string]any{"level": int32(1), "profession": "minecraft:librarian", "type": "minecraft:plains"},
	})
	actor("minecraft:armor_stand", -17, 75, 65, 0, map[string]any{})
	actor("minecraft:cat", -17, 75, 65, 0, map[string]any{"variant": "minecraft:all_black"})
	actor("minecraft:horse", -17, 75, 65, 0, map[string]any{"Variant": int32(773)})
	actor("minecraft:chest_minecart", -17, 75.5, 65, 0, map[string]any{
		"LootTable": "minecraft:chests/abandoned_mineshaft", "LootTableSeed": int64(-5),
	})
	actor("minecraft:piglin", -17, 75, 65, 0, map[string]any{
		"equipment": map[string]any{"mainhand": map[string]any{"id": "minecraft:crossbow", "count": int32(1)}},
	})
	actor("minecraft:cushion", -16.5, 75, 64.5, 90, map[string]any{"color": "light_gray"})
	actor("minecraft:hoglin", -17, 75, 65, 0, map[string]any{})
	actor("minecraft:item_frame", -16.5, 75.5, 64.97, 0, map[string]any{
		"Facing": byte(2), "Item": map[string]any{"id": "minecraft:elytra"},
	})

	tr := conversionTranslator(t)
	pos := world.ChunkPos{-2, 4}
	column := &chunk.Column{Chunk: testChunk()}
	if _, err := fillColumn(pos, column, tr, data); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"identifier": "minecraft:villager_v2", "Variant": int32(14), "MarkVariant": int32(6), "Age": int32(-21359), "IsBaby": byte(1), "Persistent": byte(1)},
		{"identifier": "minecraft:zombie_villager_v2", "Variant": int32(5), "MarkVariant": int32(0)},
		{"identifier": "minecraft:cat", "Variant": int32(9)},
		{"identifier": "minecraft:horse", "Variant": int32(5), "MarkVariant": int32(3)},
		{"identifier": "minecraft:chest_minecart", "LootTable": "loot_tables/chests/abandoned_mineshaft.json", "LootTableSeed": int32(-5)},
		{"identifier": "minecraft:piglin", "CannotHunt": byte(1)},
		{"identifier": "minecraft:cushion", "Variant": int32(7), "Yaw": float32(90)},
		{"identifier": "minecraft:hoglin", "CannotBeHunted": byte(1)},
	}
	if len(column.Entities) != len(want) {
		t.Fatalf("decoded actors = %v", column.Entities)
	}
	for i, fields := range want {
		for key, value := range fields {
			if got := column.Entities[i].Data[key]; got != value {
				t.Errorf("actor %d: %s = %v, want %v", i, key, got, value)
			}
		}
	}
	hand, _ := column.Entities[5].Data["Mainhand"].([]any)
	if len(hand) != 1 || hand[0].(map[string]any)["Name"] != "minecraft:crossbow" {
		t.Errorf("piglin holds %v", hand)
	}
	if len(column.BlockEntities) != 1 || column.BlockEntities[0].Pos != (cube.Pos{-17, 75, 64}) {
		t.Fatalf("decoded item frames = %v", column.BlockEntities)
	}
	if item, _ := column.BlockEntities[0].Data["Item"].(map[string]any); item["Name"] != "minecraft:elytra" {
		t.Errorf("item frame holds %v", item)
	}
	villager := column.Entities[0].Data
	if !slices.Equal(villager["Pos"].([]float32), []float32{-16.5, 75, 64.5}) || villager["Yaw"] != float32(90) {
		t.Errorf("villager placed at %v facing %v", villager["Pos"], villager["Yaw"])
	}
	if _, baby := column.Entities[1].Data["IsBaby"]; baby {
		t.Error("adult zombie villager decoded as a baby")
	}
	if _, err := fillColumn(pos, &chunk.Column{Chunk: testChunk()}, tr, data[:len(data)-1]); err == nil {
		t.Error("accepted truncated structure actors")
	}
	if _, err := fillColumn(world.ChunkPos{-1, 4}, &chunk.Column{Chunk: testChunk()}, tr, data); err == nil {
		t.Error("accepted structure actors outside the chunk")
	}
}
