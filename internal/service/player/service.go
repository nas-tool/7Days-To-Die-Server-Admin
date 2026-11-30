package player

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type OnlinePlayer struct {
	SteamID       string `json:"steam_id"`
	CrossID       string `json:"cross_id,omitempty"`
	EntityID      int    `json:"entity_id,omitempty"`
	Name          string `json:"name"`
	Level         int    `json:"level,omitempty"`
	Ping          int    `json:"ping,omitempty"`
	Position      string `json:"position,omitempty"`
	OnlineSeconds int64  `json:"online_seconds"`
}

type OnlineResult struct {
	Players []OnlinePlayer `json:"players"`
	Parsed  bool           `json:"parsed"`
	Total   int            `json:"total"`
}

type Service struct {
	env *env.Env

	hookMu sync.Mutex
	onJoin func(ctx context.Context, steamID string, entityID int, name string)
}

// CommandRequest 是面板向单个在线玩家下发指令的参数集合，字段含义随 Action 变化。
type CommandRequest struct {
	Action  string  `json:"action"`
	Item    string  `json:"item"`
	Amount  int     `json:"amount"`
	Quality int     `json:"quality"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Z       float64 `json:"z"`
	Target  string  `json:"target"`
	Buff    string  `json:"buff"`
	Remove  bool    `json:"remove"`
	Message string  `json:"message"`
	Line    string  `json:"line"`
}

// CommandResult 保存最终下发的指令原文与游戏回显。
type CommandResult struct {
	Command string `json:"command"`
	Output  string `json:"output"`
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

// SetJoinHook 注册新玩家进服回调，用于自动礼包等场景。
func (s *Service) SetJoinHook(hook func(ctx context.Context, steamID string, entityID int, name string)) {
	s.hookMu.Lock()
	s.onJoin = hook
	s.hookMu.Unlock()
}

// StartWatcher 周期性刷新在线列表，保证进服/离服时间线在没人打开页面时也准确。
func (s *Service) StartWatcher(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		reconciled := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			status, err := s.env.Driver.Inspect(ctx)
			if err != nil || status.State != driver.StateRunning {
				// 服务端已停：结算残留会话，避免档案页把早已离线的玩家显示成「在线中」。
				if !reconciled && err == nil {
					reconcileCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
					_, _ = s.env.DB.CloseAllOpenSessions(reconcileCtx, time.Now().UTC())
					cancel()
					reconciled = true
				}
				continue
			}
			reconciled = false
			tickCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			_, _ = s.Online(tickCtx)
			cancel()
		}
	}()
}

func (s *Service) Online(ctx context.Context) (OnlineResult, error) {
	status, err := s.env.Driver.Inspect(ctx)
	if err != nil {
		return OnlineResult{Players: []OnlinePlayer{}}, err
	}
	if status.State != driver.StateRunning {
		return OnlineResult{Players: []OnlinePlayer{}}, apperr.Newf(
			apperr.CodeServerNotRunning,
			"服务器未运行（当前状态：%s），启动服务器后再查看在线玩家", status.State)
	}
	output, err := s.env.Telnet.Send(ctx, "lp")
	if err != nil {
		return OnlineResult{Players: []OnlinePlayer{}}, err
	}
	parsedPlayers, parsed := game.ParsePlayers(output)
	if parsed {
		if total, ok := game.PlayerTotal(output); ok && total > len(parsedPlayers) {
			if retry, retryErr := s.env.Telnet.Send(ctx, "lp"); retryErr == nil {
				if retryPlayers, retryParsed := game.ParsePlayers(retry); retryParsed && len(retryPlayers) > len(parsedPlayers) {
					parsedPlayers, parsed = retryPlayers, retryParsed
				}
			}
		}
	}
	if !parsed {
		return OnlineResult{Players: []OnlinePlayer{}, Parsed: false}, nil
	}
	now := time.Now().UTC()
	seen := make(map[string]struct{}, len(parsedPlayers))
	result := OnlineResult{Players: make([]OnlinePlayer, 0, len(parsedPlayers)), Parsed: true}
	for _, item := range parsedPlayers {
		if item.SteamID != "" {
			seen[item.SteamID] = struct{}{}
			_ = s.env.DB.TouchPlayer(ctx, item.SteamID, item.Name, now)
		}
		result.Players = append(result.Players, OnlinePlayer{
			SteamID:  item.SteamID,
			CrossID:  item.CrossID,
			EntityID: item.EntityID,
			Name:     item.Name,
			Level:    item.Level,
			Ping:     item.Ping,
			Position: item.Position,
		})
	}
	joined := s.syncSessions(ctx, seen, now)
	s.notifyJoins(ctx, joined, result.Players)
	sessions, err := s.env.DB.ListOnlineSessions(ctx)
	if err == nil {
		index := make(map[string]time.Time, len(sessions))
		for _, session := range sessions {
			index[session.SteamID] = session.JoinedAt
		}
		for i := range result.Players {
			if joinedAt, ok := index[result.Players[i].SteamID]; ok {
				result.Players[i].OnlineSeconds = int64(now.Sub(joinedAt).Seconds())
			}
		}
	}
	result.Total = len(result.Players)
	return result, nil
}

func (s *Service) syncSessions(ctx context.Context, online map[string]struct{}, now time.Time) []string {
	existing, err := s.env.DB.ListOnlineSessions(ctx)
	if err != nil {
		return nil
	}
	joined := make([]string, 0, 4)
	known := make(map[string]struct{}, len(existing))
	for _, session := range existing {
		known[session.SteamID] = struct{}{}
		if _, alive := online[session.SteamID]; !alive {
			_ = s.env.DB.ClosePlayerSession(ctx, session.SteamID, now)
		}
	}
	for steamID := range online {
		if _, ok := known[steamID]; !ok {
			_ = s.env.DB.OpenPlayerSession(ctx, steamID, "", now)
			joined = append(joined, steamID)
		}
	}
	return joined
}

// notifyJoins 在后台触发进服回调，避免礼包下发拖慢在线列表响应。
func (s *Service) notifyJoins(ctx context.Context, joined []string, players []OnlinePlayer) {
	if len(joined) == 0 {
		return
	}
	s.hookMu.Lock()
	hook := s.onJoin
	s.hookMu.Unlock()
	if hook == nil {
		return
	}
	index := make(map[string]OnlinePlayer, len(players))
	for _, player := range players {
		index[player.SteamID] = player
	}
	for _, steamID := range joined {
		player, ok := index[steamID]
		if !ok {
			continue
		}
		go hook(ctx, player.SteamID, player.EntityID, player.Name)
	}
}

// Profile 是玩家档案页需要的聚合数据。
type Profile struct {
	Player   store.Player          `json:"player"`
	Online   bool                  `json:"online"`
	Sessions []store.PlayerSession `json:"sessions"`
	Bans     []store.Ban           `json:"bans"`
}

// Profile 聚合玩家基础信息、最近会话与封禁记录。
func (s *Service) Profile(ctx context.Context, steamID string) (Profile, error) {
	if err := s.requireSteamID(steamID); err != nil {
		return Profile{}, err
	}
	player, err := s.env.DB.PlayerBySteamID(ctx, steamID)
	if err != nil {
		return Profile{}, err
	}
	profile := Profile{Player: player, Sessions: []store.PlayerSession{}, Bans: []store.Ban{}}
	if sessions, err := s.env.DB.ListPlayerSessions(ctx, steamID, 30); err == nil {
		profile.Sessions = sessions
	}
	if bans, err := s.env.DB.PlayerBans(ctx, steamID); err == nil {
		profile.Bans = bans
	}
	if online, err := s.onlineSteamIDs(ctx); err == nil {
		_, profile.Online = online[steamID]
	}
	return profile, nil
}

// SetTags 保存玩家标签（逗号分隔）。
func (s *Service) SetTags(ctx context.Context, actorID, steamID, tags string) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	cleaned := strings.TrimSpace(tags)
	if len([]rune(cleaned)) > 120 {
		return apperr.New(apperr.CodeValidationFailed, "标签最多 120 个字符").
			WithField("tags", "缩短标签内容")
	}
	if err := s.env.DB.UpdatePlayerTags(ctx, steamID, cleaned); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.tags",
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"tags": cleaned},
	})
}

func (s *Service) List(ctx context.Context, limit int) ([]store.Player, error) {
	return s.env.DB.ListPlayers(ctx, limit)
}

func (s *Service) Get(ctx context.Context, steamID string) (store.Player, error) {
	return s.env.DB.PlayerBySteamID(ctx, steamID)
}

func (s *Service) Kick(ctx context.Context, actorID, steamID, reason string) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	online, err := s.onlineSteamIDs(ctx)
	if err != nil {
		return err
	}
	return s.kick(ctx, actorID, steamID, reason, online)
}

func (s *Service) kick(ctx context.Context, actorID, steamID, reason string, online map[string]struct{}) error {
	if online != nil {
		if _, ok := online[steamID]; !ok {
			return apperr.New(apperr.CodeNotFound, "该玩家当前不在线，无法踢出")
		}
	}
	if _, err := s.send(ctx, game.Kick(steamID, reason)); err != nil {
		return err
	}
	_ = s.env.DB.ClosePlayerSession(ctx, steamID, time.Now().UTC())
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionPlayerKick,
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"reason": reason},
	})
}

// send 发送指令并检查游戏回显。
func (s *Service) send(ctx context.Context, command string) (string, error) {
	output, err := s.env.Telnet.Send(ctx, command)
	if err != nil {
		return "", err
	}
	if failure := game.CommandFailure(output); failure != "" {
		return "", apperr.Newf(apperr.CodeGameCommandFailed, "游戏拒绝了该指令：%s", failure).
			WithDetails(map[string]any{"command": command, "reply": failure})
	}
	return output, nil
}

// onlineSteamIDs 返回当前在线的 SteamID 集合；解析不出结果时返回 nil。
func (s *Service) onlineSteamIDs(ctx context.Context) (map[string]struct{}, error) {
	output, err := s.env.Telnet.Send(ctx, "lp")
	if err != nil {
		return nil, err
	}
	players, parsed := game.ParsePlayers(output)
	if !parsed {
		return nil, nil
	}
	ids := make(map[string]struct{}, len(players))
	for _, item := range players {
		if item.SteamID != "" {
			ids[item.SteamID] = struct{}{}
		}
	}
	return ids, nil
}

func (s *Service) Ban(ctx context.Context, actorID, steamID, name, reason string, durationHours int) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	if _, err := s.send(ctx, game.Ban(steamID, reason, durationHours)); err != nil {
		return err
	}
	now := time.Now().UTC()
	ban := store.Ban{
		ID:         store.NewID(),
		SteamID:    steamID,
		PlayerName: name,
		Reason:     reason,
		BannedBy:   actorID,
		BannedAt:   now,
		Source:     "panel",
	}
	if durationHours > 0 {
		expires := now.Add(time.Duration(durationHours) * time.Hour)
		ban.ExpiresAt = &expires
	}
	if err := s.env.DB.InsertBan(ctx, ban); err != nil {
		return err
	}
	_ = s.env.DB.ClosePlayerSession(ctx, steamID, now)
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.ban",
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"reason": reason, "duration_hours": durationHours},
	})
}

func (s *Service) Unban(ctx context.Context, actorID, steamID string) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	name := ""
	if player, err := s.env.DB.PlayerBySteamID(ctx, steamID); err == nil {
		name = player.Name
	}
	listing, err := s.env.Telnet.Send(ctx, "ban list")
	if err != nil {
		return err
	}
	entries := game.ParseBanEntries(listing)
	target := game.FindBanUserID(entries, steamID, name)
	if target == "" && len(entries) > 0 {
		return apperr.New(apperr.CodeNotFound, "游戏封禁列表里没有匹配到该玩家，请到游戏控制台核对后再操作").
			WithDetails(map[string]any{"ban_entries": len(entries), "player_name": name})
	}
	if target != "" {
		if _, err := s.send(ctx, "ban remove "+target); err != nil {
			return err
		}
	}
	if err := s.env.DB.LiftBan(ctx, steamID, actorID, time.Now().UTC()); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.unban",
		TargetType: "player",
		TargetID:   steamID,
	})
}

func (s *Service) SetAdmin(ctx context.Context, actorID, steamID string, level int) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	if _, err := s.send(ctx, game.SetAdmin(steamID, level)); err != nil {
		return err
	}
	enabled := level >= 0
	if err := s.env.DB.SetPlayerFlags(ctx, steamID, &enabled, nil); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.admin_add",
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"level": level},
	})
}

func (s *Service) SetWhitelist(ctx context.Context, actorID, steamID string, enabled bool) error {
	if err := s.requireSteamID(steamID); err != nil {
		return err
	}
	if _, err := s.send(ctx, game.SetWhitelist(steamID, enabled)); err != nil {
		return err
	}
	if err := s.env.DB.SetPlayerFlags(ctx, steamID, nil, &enabled); err != nil {
		return err
	}
	action := "player.whitelist_remove"
	if enabled {
		action = "player.whitelist_add"
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     action,
		TargetType: "player",
		TargetID:   steamID,
	})
}

func (s *Service) Broadcast(ctx context.Context, actorID, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return apperr.New(apperr.CodeValidationFailed, "消息不能为空").WithField("message", "不能为空")
	}
	if len([]rune(message)) > 300 {
		return apperr.New(apperr.CodeValidationFailed, "消息过长").WithField("message", "最多 300 字")
	}
	if _, err := s.env.Telnet.Send(ctx, game.Broadcast(message)); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "player.broadcast",
		TargetType: "player",
		Detail:     map[string]any{"message": message},
	})
}

func (s *Service) BatchKick(ctx context.Context, actorID string, steamIDs []string, reason string) (map[string]string, error) {
	if len(steamIDs) == 0 {
		return nil, apperr.New(apperr.CodeValidationFailed, "请选择要踢出的玩家")
	}
	if len(steamIDs) > 50 {
		return nil, apperr.New(apperr.CodeValidationFailed, "单次最多操作 50 名玩家")
	}
	results := make(map[string]string, len(steamIDs))
	online, err := s.onlineSteamIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, steamID := range steamIDs {
		if err := s.requireSteamID(steamID); err != nil {
			results[steamID] = err.Error()
			continue
		}
		if err := s.kick(ctx, actorID, steamID, reason, online); err != nil {
			results[steamID] = err.Error()
			continue
		}
		results[steamID] = "ok"
	}
	return results, nil
}

func (s *Service) Bans(ctx context.Context, activeOnly bool, limit int) ([]store.Ban, error) {
	return s.env.DB.ListBans(ctx, activeOnly, limit)
}

var (
	gameItemPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	gameBuffPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:-]{0,63}$`)
)

// adminVerbs 是「自定义指令」允许的动作；踢人、封禁、权限变更走各自的高危接口。
var adminVerbs = map[string]struct{}{
	"give":           {},
	"teleportplayer": {},
	"kill":           {},
	"buffplayer":     {},
	"debuffplayer":   {},
	"givexp":         {},
	"pm":             {},
	"say":            {},
}

// RunCommand 向单个在线玩家下发一条管理指令，返回指令原文与游戏回显。
func (s *Service) RunCommand(ctx context.Context, actorID, steamID string, request CommandRequest, privileged bool) (CommandResult, error) {
	if err := s.requireSteamID(steamID); err != nil {
		return CommandResult{}, err
	}
	online, err := s.Online(ctx)
	if err != nil {
		return CommandResult{}, err
	}
	target := ""
	for _, item := range online.Players {
		if item.SteamID != steamID {
			continue
		}
		if item.EntityID > 0 {
			target = strconv.Itoa(item.EntityID)
		} else {
			target = game.PlatformUserID(item.SteamID)
		}
		break
	}
	if target == "" {
		return CommandResult{}, apperr.New(apperr.CodeNotFound, "该玩家当前不在线，无法下发指令")
	}
	command, err := buildPlayerCommand(request.Action, target, request, privileged)
	if err != nil {
		return CommandResult{}, err
	}
	output, err := s.send(ctx, command)
	if err != nil {
		return CommandResult{}, err
	}
	if err := s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionPlayerCommand,
		TargetType: "player",
		TargetID:   steamID,
		Detail:     map[string]any{"action": request.Action, "command": command},
	}); err != nil {
		return CommandResult{}, err
	}
	return CommandResult{Command: command, Output: output}, nil
}

func buildPlayerCommand(action, target string, request CommandRequest, privileged bool) (string, error) {
	switch action {
	case "give":
		item := strings.TrimSpace(request.Item)
		if !gameItemPattern.MatchString(item) {
			return "", invalidField("item", "物品名只能是字母、数字、下划线或点，最多 64 字符")
		}
		if request.Amount <= 0 || request.Amount > 10000 {
			return "", invalidField("amount", "数量需在 1-10000 之间")
		}
		if request.Quality < 0 || request.Quality > 6 {
			return "", invalidField("quality", "品质需在 1-6 之间，留空表示使用默认品质")
		}
		return game.GiveItem(target, item, request.Amount, request.Quality), nil
	case "teleport":
		if math.Abs(request.X) > 200000 || math.Abs(request.Y) > 200000 || math.Abs(request.Z) > 200000 {
			return "", invalidField("x", "坐标超出可用范围")
		}
		return game.TeleportPlayer(target, request.X, request.Y, request.Z), nil
	case "teleport_to":
		destination := strings.TrimSpace(request.Target)
		if !gameBuffPattern.MatchString(destination) {
			return "", invalidField("target", "请选择一名在线玩家")
		}
		return game.TeleportPlayerTo(target, destination), nil
	case "kill":
		return game.KillPlayer(target), nil
	case "xp":
		if request.Amount <= 0 || request.Amount > 1000000 {
			return "", invalidField("amount", "经验值需在 1-1000000 之间")
		}
		return game.GiveXP(target, request.Amount), nil
	case "buff", "debuff":
		buff := strings.TrimSpace(request.Buff)
		if !gameBuffPattern.MatchString(buff) {
			return "", invalidField("buff", "Buff 名只能是字母、数字、下划线或冒号，最多 64 字符")
		}
		if action == "buff" {
			return game.ApplyBuff(target, buff), nil
		}
		return game.RemoveBuff(target, buff), nil
	case "pm":
		message := strings.TrimSpace(request.Message)
		if message == "" {
			return "", invalidField("message", "私聊内容不能为空")
		}
		if len([]rune(message)) > 200 {
			return "", invalidField("message", "私聊内容最多 200 字")
		}
		return game.PrivateMessage(target, message), nil
	case "custom":
		line := strings.TrimSpace(request.Line)
		if line == "" || len(line) > 300 {
			return "", invalidField("line", "指令长度需在 1-300 字节之间")
		}
		if strings.ContainsAny(line, "\r\n") {
			return "", invalidField("line", "指令不能包含换行")
		}
		if !privileged {
			if _, ok := adminVerbs[game.CommandName(line)]; !ok {
				return "", invalidField("line", "该指令不在可用范围内")
			}
		}
		return line, nil
	default:
		return "", apperr.New(apperr.CodeValidationFailed, "未知的指令类型").WithField("action", "不支持的动作")
	}
}

func invalidField(field, message string) error {
	return apperr.New(apperr.CodeValidationFailed, message).WithField(field, message)
}

func (s *Service) requireSteamID(steamID string) error {
	if len(steamID) != 17 || !isNumeric(steamID) {
		return apperr.New(apperr.CodeValidationFailed, "SteamID 格式不正确").WithField("steam_id", "应为 17 位数字")
	}
	return nil
}

func isNumeric(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return value != ""
}
