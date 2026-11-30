package gamecatalog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

const (
	itemCacheTTL    = 10 * time.Minute
	commandCacheTTL = time.Minute
)

var commandNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// Service 提供物品与指令清单；物品来自游戏配置文件，指令来自 Telnet `help` 回显。
type Service struct {
	env *env.Env
	mu  sync.Mutex

	itemKey    string
	itemsAt    time.Time
	items      []Item
	commands   []Command
	commandsAt time.Time
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

// Items 返回 `give` 可用的物品清单，配置文件未变化时走内存缓存。
func (s *Service) Items(_ context.Context) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	configDir := filepath.Join(s.env.Driver.Paths().InstallDir, "Data", "Config")
	itemsPath := filepath.Join(configDir, "items.xml")
	info, err := os.Stat(itemsPath)
	if err != nil {
		return nil, apperr.Newf(apperr.CodeNotFound, "未找到物品配置 %s，请确认游戏服务端已安装", itemsPath)
	}
	localePath := filepath.Join(configDir, "Localization.csv")
	key := fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
	if localeInfo, statErr := os.Stat(localePath); statErr == nil {
		key = fmt.Sprintf("%s|%d-%d", key, localeInfo.ModTime().UnixNano(), localeInfo.Size())
	}
	if key == s.itemKey && len(s.items) > 0 && time.Since(s.itemsAt) < itemCacheTTL {
		return s.items, nil
	}

	file, err := os.Open(itemsPath)
	if err != nil {
		return nil, apperr.Newf(apperr.CodeInternal, "读取物品配置失败：%s", err.Error())
	}
	names, parseErr := ParseItems(file)
	_ = file.Close()
	if parseErr != nil {
		return nil, apperr.Newf(apperr.CodeInternal, "解析 items.xml 失败：%s", parseErr.Error())
	}

	labels := make(map[string]string, len(names))
	if localeFile, openErr := os.Open(localePath); openErr == nil {
		keys := make(map[string]struct{}, len(names))
		for _, name := range names {
			keys[name] = struct{}{}
		}
		if parsed, parseErr := ParseLocalization(localeFile, keys); parseErr == nil {
			labels = parsed
		}
		_ = localeFile.Close()
	}

	playable := names[:0]
	for _, name := range names {
		if strings.HasPrefix(name, "TEST_") {
			continue
		}
		playable = append(playable, name)
	}
	s.items = MergeItems(playable, labels)
	s.itemKey = key
	s.itemsAt = time.Now()
	return s.items, nil
}

// Commands 返回游戏控制台的指令清单，缓存 1 分钟。
func (s *Service) Commands(ctx context.Context) ([]Command, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.commands) > 0 && time.Since(s.commandsAt) < commandCacheTTL {
		return s.commands, nil
	}
	output, err := s.env.Telnet.Send(ctx, "help")
	if err != nil {
		return nil, err
	}
	commands := ParseHelp(output)
	if len(commands) == 0 {
		return nil, apperr.New(apperr.CodeServiceUnavailable, "无法解析游戏返回的指令列表，请确认服务端已启动")
	}
	s.commands, s.commandsAt = commands, time.Now()
	return commands, nil
}

// CommandHelp 返回单条指令的 `help` 原文。
func (s *Service) CommandHelp(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if !commandNamePattern.MatchString(name) {
		return "", apperr.New(apperr.CodeValidationFailed, "指令名不合法").WithField("name", "只允许字母、数字与下划线")
	}
	return s.env.Telnet.Send(ctx, "help "+name)
}
