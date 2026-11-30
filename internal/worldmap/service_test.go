package worldmap_test

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver/native"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/worldmap"
)

func TestMap_GeneratesTerrainAndCaches(t *testing.T) {
	root := t.TempDir()
	serverDir := filepath.Join(root, "server")
	writeConfig(t, serverDir, "TestWorld")
	writeWorld(t, filepath.Join(serverDir, "Data", "Worlds", "TestWorld"), 64)

	service := newService(root, serverDir)
	first, err := service.Map(context.Background())
	if err != nil {
		t.Fatalf("生成地图失败: %v", err)
	}
	if first.Meta.World != "TestWorld" || first.Meta.Size != 64 || first.Meta.Pixels != 64 {
		t.Fatalf("元信息不符: %+v", first.Meta)
	}
	info, err := os.Stat(first.Path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("地图文件不存在: %v", err)
	}

	file, err := os.Open(first.Path)
	if err != nil {
		t.Fatalf("打开地图失败: %v", err)
	}
	img, err := png.Decode(file)
	file.Close()
	if err != nil {
		t.Fatalf("解码地图失败: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 64 || bounds.Dy() != 64 {
		t.Fatalf("地图尺寸 = %v，期望 64x64", bounds)
	}

	landR, landG, landB, _ := img.At(2, 32).RGBA()
	if !(landG > landR && landG > landB) {
		t.Errorf("陆地应为绿色调，实际 r=%d g=%d b=%d", landR>>8, landG>>8, landB>>8)
	}
	waterR, waterG, waterB, _ := img.At(60, 32).RGBA()
	if !(waterB > waterR && waterB > waterG) {
		t.Errorf("低洼处应为蓝色调，实际 r=%d g=%d b=%d", waterR>>8, waterG>>8, waterB>>8)
	}

	second, err := service.Map(context.Background())
	if err != nil {
		t.Fatalf("二次读取失败: %v", err)
	}
	if second.Meta.Key != first.Meta.Key || second.Path != first.Path {
		t.Errorf("应命中缓存，实际 key %s -> %s", first.Meta.Key, second.Meta.Key)
	}
}

func TestMap_MissingWorldReturnsNotFound(t *testing.T) {
	root := t.TempDir()
	serverDir := filepath.Join(root, "server")
	writeConfig(t, serverDir, "GhostWorld")

	service := newService(root, serverDir)
	if _, err := service.Map(context.Background()); err == nil {
		t.Fatal("世界数据缺失时应返回错误")
	}
}

func TestMap_RejectsCorruptHeightmap(t *testing.T) {
	root := t.TempDir()
	serverDir := filepath.Join(root, "server")
	writeConfig(t, serverDir, "BrokenWorld")
	worldDir := filepath.Join(serverDir, "Data", "Worlds", "BrokenWorld")
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "dtm.raw"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}

	service := newService(root, serverDir)
	if _, err := service.Map(context.Background()); err == nil {
		t.Fatal("高度图尺寸非法时应返回错误")
	}
}

func newService(root, serverDir string) *worldmap.Service {
	driver := native.New(native.Options{
		InstallDir: serverDir,
		DataDir:    filepath.Join(root, "data"),
		LogDir:     filepath.Join(root, "logs"),
		RunDir:     filepath.Join(root, "run"),
	})
	return worldmap.New(&env.Env{Driver: driver, DataDir: root})
}

func writeConfig(t *testing.T, serverDir, world string) {
	t.Helper()
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "<ServerSettings>\n" +
		"\t<property name=\"GameWorld\"\tvalue=\"" + world + "\"/>\n" +
		"\t<property name=\"GameName\"\tvalue=\"MyGame\"/>\n" +
		"</ServerSettings>\n"
	if err := os.WriteFile(filepath.Join(serverDir, "serverconfig.xml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeWorld(t *testing.T, dir string, size int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, size*size*2)
	for z := 0; z < size; z++ {
		for x := 0; x < size; x++ {
			height := 50
			if x >= size/2 {
				height = 10
			}
			value := uint16(65535 - height*1000)
			binary.LittleEndian.PutUint16(raw[(z*size+x)*2:], value)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "dtm.raw"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	biomes := image.NewRGBA(image.Rect(0, 0, size/2, size/2))
	for y := 0; y < size/2; y++ {
		for x := 0; x < size/2; x++ {
			biomes.SetRGBA(x, y, color.RGBA{0, 64, 0, 0xff})
		}
	}
	file, err := os.Create(filepath.Join(dir, "biomes.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, biomes); err != nil {
		t.Fatal(err)
	}
}
