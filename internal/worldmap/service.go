package worldmap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

const outputSize = 2048

type Meta struct {
	World          string    `json:"world"`
	Size           int       `json:"size"`
	Pixels         int       `json:"pixels"`
	BlocksPerPixel float64   `json:"blocks_per_pixel"`
	WaterLevel     int       `json:"water_level"`
	Key            string    `json:"key"`
	GeneratedAt    time.Time `json:"generated_at"`
}

type Result struct {
	Meta Meta
	Path string
}

type Service struct {
	env *env.Env
	mu  sync.Mutex
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) Map(ctx context.Context) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	worldDir, worldName, size, err := s.locateWorld()
	if err != nil {
		return Result{}, err
	}
	dtmPath := filepath.Join(worldDir, "dtm.raw")
	biomesPath := filepath.Join(worldDir, "biomes.png")

	pixels := outputSize
	if size < pixels {
		pixels = size
	}

	key, generatedAt, err := s.cacheKey(worldName, size, pixels, dtmPath, biomesPath)
	if err != nil {
		return Result{}, err
	}
	cacheDir := filepath.Join(s.env.DataDir, "cache", "worldmap")
	pngPath := filepath.Join(cacheDir, key+".png")
	metaPath := filepath.Join(cacheDir, key+".json")

	meta := Meta{
		World:          worldName,
		Size:           size,
		Pixels:         pixels,
		BlocksPerPixel: float64(size) / float64(pixels),
		WaterLevel:     int(waterLevel),
		Key:            key,
		GeneratedAt:    generatedAt,
	}

	if info, err := os.Stat(pngPath); err == nil && info.Size() > 0 {
		return Result{Meta: meta, Path: pngPath}, nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return Result{}, apperr.Wrap(apperr.CodeInternal, "创建地图缓存目录失败", err)
	}

	img, err := renderWorld(ctx, dtmPath, biomesPath, size, pixels)
	if err != nil {
		return Result{}, apperr.Wrap(apperr.CodeInternal, "生成世界地图失败", err)
	}
	if err := writeAtomically(pngPath, func(f *os.File) error { return png.Encode(f, img) }); err != nil {
		return Result{}, apperr.Wrap(apperr.CodeInternal, "写入世界地图失败", err)
	}
	if payload, err := json.Marshal(meta); err == nil {
		_ = writeAtomically(metaPath, func(f *os.File) error {
			_, err := f.Write(payload)
			return err
		})
	}
	return Result{Meta: meta, Path: pngPath}, nil
}

func (s *Service) locateWorld() (string, string, int, error) {
	paths := s.env.Driver.Paths()
	installDir := strings.TrimSpace(paths.InstallDir)
	if installDir == "" {
		return "", "", 0, apperr.New(apperr.CodeDriverNotReady, "尚未配置服务端目录，无法读取世界地图")
	}

	worldName := ""
	gameName := ""
	if document, err := servercfg.Load(paths.ConfigFile); err == nil {
		values := document.Values()
		worldName = strings.TrimSpace(values["GameWorld"])
		gameName = strings.TrimSpace(values["GameName"])
	}
	if worldName == "" {
		worldName = "Navezgane"
	}
	if strings.EqualFold(worldName, "RWG") && gameName != "" {
		worldName = gameName
	}

	worldRoot := filepath.Join(installDir, "Data", "Worlds")
	candidates := []string{worldName}
	if gameName != "" && gameName != worldName {
		candidates = append(candidates, gameName)
	}
	if resolved, ok := newestWorld(worldRoot); ok {
		candidates = append(candidates, resolved)
	}

	for _, candidate := range candidates {
		dir := filepath.Join(worldRoot, candidate)
		dtm := filepath.Join(dir, "dtm.raw")
		info, err := os.Stat(dtm)
		if err != nil || info.Size() <= 0 {
			continue
		}
		bytes := info.Size()
		if bytes%2 != 0 {
			continue
		}
		size := int(math.Round(math.Sqrt(float64(bytes / 2))))
		if int64(size*size*2) != bytes || size <= 0 {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "biomes.png")); err != nil {
			continue
		}
		return dir, candidate, size, nil
	}
	return "", "", 0, apperr.Newf(apperr.CodeNotFound,
		"在世界目录 %s 下找不到 %s 的地形数据，请确认服务端已安装且至少生成过一次世界", worldRoot, worldName)
}

func newestWorld(root string) (string, bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	best := ""
	var bestTime time.Time
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(bestTime) {
			best, bestTime = entry.Name(), info.ModTime()
		}
	}
	return best, best != ""
}

func (s *Service) cacheKey(world string, size, pixels int, dtmPath, biomesPath string) (string, time.Time, error) {
	dtmInfo, err := os.Stat(dtmPath)
	if err != nil {
		return "", time.Time{}, err
	}
	biomesInfo, err := os.Stat(biomesPath)
	if err != nil {
		return "", time.Time{}, err
	}
	stamp := fmt.Sprintf("%s|%d|%d|%d|%d", world, size, pixels,
		dtmInfo.ModTime().UnixNano(), biomesInfo.ModTime().UnixNano())
	sum := sha256.Sum256([]byte(stamp))
	generated := dtmInfo.ModTime()
	if biomesInfo.ModTime().After(generated) {
		generated = biomesInfo.ModTime()
	}
	return hex.EncodeToString(sum[:8]), generated, nil
}

func writeAtomically(path string, write func(*os.File) error) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := write(temp); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
