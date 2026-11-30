package whitelist

import (
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/serveradmin"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

var steamIDPattern = regexp.MustCompile(`^[0-9]{17}$`)
var eosIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Item 是白名单的一行，合并了文件、面板玩家库与在线状态。
type Item struct {
	SteamID  string `json:"steam_id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Group    bool   `json:"group"`
	Online   bool   `json:"online"`
	Known    bool   `json:"known"`
	Note     string `json:"note,omitempty"`
}

// View 是白名单页的完整数据。
type View struct {
	Items      []Item `json:"items"`
	FilePath   string `json:"file_path"`
	FileExists bool   `json:"file_exists"`
	Warning    string `json:"warning,omitempty"`
	LiveOnly   bool   `json:"live_only"`
}

type Service struct {
	env *env.Env
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) path() string {
	return serveradmin.PathFor(s.env.Driver.Paths().SavesDir)
}

// List 以 serveradmin.xml 为准展示白名单；文件不存在时退回面板数据库标记。
func (s *Service) List(ctx context.Context) (View, error) {
	path := s.path()
	document, err := serveradmin.Load(path)
	if err != nil {
		return View{}, apperr.Wrap(apperr.CodeInternal, "读取 serveradmin.xml 失败", err)
	}
	view := View{FilePath: path, FileExists: document.Exists(), Items: make([]Item, 0, 8)}
	online := s.onlineSet(ctx)

	if !document.Exists() {
		view.Warning = "还没有找到 serveradmin.xml（游戏首次启动并保存后才会生成），下面显示的是面板记录的标记。"
		players, listErr := s.env.DB.ListPlayers(ctx, 1000)
		if listErr != nil {
			return view, nil
		}
		for _, player := range players {
			if !player.IsWhitelisted {
				continue
			}
			_, isOnline := online[player.SteamID]
			view.Items = append(view.Items, Item{
				SteamID:  player.SteamID,
				Name:     player.Name,
				Platform: serveradmin.DetectPlatform(player.SteamID),
				Online:   isOnline,
				Known:    true,
			})
		}
		return view, nil
	}

	known, _ := s.env.DB.ListPlayers(ctx, 1000)
	names := make(map[string]string, len(known))
	for _, player := range known {
		names[player.SteamID] = player.Name
	}
	for _, entry := range document.Entries() {
		_, isOnline := online[entry.SteamID]
		name := entry.Name
		if name == "" {
			name = names[entry.SteamID]
		}
		view.Items = append(view.Items, Item{
			SteamID:  entry.SteamID,
			Name:     name,
			Platform: entry.Platform,
			Group:    entry.Group,
			Online:   isOnline,
			Known:    names[entry.SteamID] != "",
		})
	}
	if len(view.Items) > 0 {
		view.Warning = "白名单里只要有条目，服务器就处于「仅白名单可进」模式，移除最后一条才会关闭。"
	}
	return view, nil
}

// Add 同时写入 serveradmin.xml 与游戏运行时状态，避免重启后丢失。
func (s *Service) Add(ctx context.Context, actorID, steamID, name string) (Item, error) {
	steamID = strings.TrimSpace(steamID)
	if !steamIDPattern.MatchString(steamID) && !eosIDPattern.MatchString(steamID) {
		return Item{}, apperr.New(apperr.CodeValidationFailed, "SteamID 应为 17 位数字，EOS ID 为 32 位十六进制").
			WithField("steam_id", "请填写正确的 SteamID64 或 EOS ID")
	}
	path := s.path()
	document, err := serveradmin.Load(path)
	if err != nil {
		return Item{}, apperr.Wrap(apperr.CodeInternal, "读取 serveradmin.xml 失败", err)
	}
	entry := serveradmin.Entry{SteamID: steamID, Name: strings.TrimSpace(name)}
	if _, err := document.Add(entry); err != nil {
		return Item{}, apperr.Newf(apperr.CodeValidationFailed, "写入白名单失败：%s", err.Error()).
			WithField("steam_id", "请确认游戏已经启动过一次并生成了 serveradmin.xml")
	}
	if err := document.Save(); err != nil {
		return Item{}, apperr.Wrap(apperr.CodeInternal, "保存 serveradmin.xml 失败", err)
	}

	// 游戏运行中再用指令同步一次，保证不用重启就生效。
	liveApplied := true
	if status, inspectErr := s.env.Driver.Inspect(ctx); inspectErr == nil && status.State == driver.StateRunning {
		if _, sendErr := s.env.Telnet.Send(ctx, game.SetWhitelist(steamID, true)); sendErr != nil {
			liveApplied = false
		}
	}
	_ = s.env.DB.SetPlayerFlags(ctx, steamID, nil, boolPtr(true))
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.whitelist_add",
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"name": entry.Name, "live_applied": liveApplied},
	})
	item := Item{SteamID: steamID, Name: entry.Name, Platform: serveradmin.DetectPlatform(steamID)}
	if !liveApplied {
		item.Note = "已写入文件，但游戏未运行或指令被拒绝，重启后生效"
	}
	return item, nil
}

// Remove 从文件与运行时同时移除。
func (s *Service) Remove(ctx context.Context, actorID, steamID string) error {
	path := s.path()
	document, err := serveradmin.Load(path)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "读取 serveradmin.xml 失败", err)
	}
	if _, err := document.Remove(steamID); err != nil {
		return apperr.Newf(apperr.CodeValidationFailed, "移除白名单失败：%s", err.Error())
	}
	if err := document.Save(); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "保存 serveradmin.xml 失败", err)
	}
	if status, inspectErr := s.env.Driver.Inspect(ctx); inspectErr == nil && status.State == driver.StateRunning {
		_, _ = s.env.Telnet.Send(ctx, game.SetWhitelist(steamID, false))
	}
	_ = s.env.DB.SetPlayerFlags(ctx, steamID, nil, boolPtr(false))
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.whitelist_remove",
		TargetType: "player",
		TargetID:   steamID,
	})
}

// SyncFromFile 以 serveradmin.xml 为准，刷新面板里的白名单标记。
func (s *Service) SyncFromFile(ctx context.Context, actorID string) (int, error) {
	document, err := serveradmin.Load(s.path())
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "读取 serveradmin.xml 失败", err)
	}
	if !document.Exists() {
		return 0, apperr.New(apperr.CodeNotFound, "还没有找到 serveradmin.xml，无法同步")
	}
	entries := document.Entries()
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.Group {
			ids = append(ids, entry.SteamID)
		}
	}
	affected, err := s.env.DB.ReplaceWhitelistFlags(ctx, ids)
	if err != nil {
		return 0, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.whitelist_sync",
		TargetType: "whitelist",
		Detail:     map[string]any{"entries": len(ids), "updated_players": affected},
	})
	return len(ids), nil
}

// FileInfo 返回路径与是否存在，供前端提示用。
func (s *Service) FileInfo() (string, bool) {
	path := s.path()
	if _, err := os.Stat(path); err == nil {
		return path, true
	}
	return path, false
}

func (s *Service) onlineSet(ctx context.Context) map[string]struct{} {
	result := make(map[string]struct{})
	status, err := s.env.Driver.Inspect(ctx)
	if err != nil || status.State != driver.StateRunning {
		return result
	}
	output, err := s.env.Telnet.Send(ctx, "lp")
	if err != nil {
		return result
	}
	players, parsed := game.ParsePlayers(output)
	if !parsed {
		return result
	}
	for _, player := range players {
		if player.SteamID != "" {
			result[player.SteamID] = struct{}{}
		}
	}
	return result
}

func boolPtr(value bool) *bool {
	return &value
}
