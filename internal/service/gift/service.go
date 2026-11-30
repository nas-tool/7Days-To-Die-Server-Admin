package gift

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	maxLines     = 20
	maxLineBytes = 200
	maxTargets   = 50
	actorAuto    = "auto-join"
)

// Pack 是面板侧的礼包视图，指令行支持 {player} / {steamid} / {name} 占位符。
type Pack struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Lines       []string `json:"lines"`
	AutoJoin    bool     `json:"auto_join"`
	OnlyNew     bool     `json:"only_new"`
	Enabled     bool     `json:"enabled"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
	UpdatedBy   string   `json:"updated_by"`
}

type SaveRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Lines       []string `json:"lines"`
	AutoJoin    bool     `json:"auto_join"`
	OnlyNew     bool     `json:"only_new"`
	Enabled     bool     `json:"enabled"`
}

type SendRequest struct {
	SteamIDs []string `json:"steam_ids"`
	All      bool     `json:"all"`
}

type SendResult struct {
	SteamID string `json:"steam_id"`
	Name    string `json:"name"`
	Sent    bool   `json:"sent"`
	Output  string `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
}

type SendResponse struct {
	PackID  string       `json:"pack_id"`
	Total   int          `json:"total"`
	Failed  int          `json:"failed"`
	Results []SendResult `json:"results"`
}

type Service struct {
	env *env.Env
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) List(ctx context.Context) ([]Pack, error) {
	packs, err := s.env.DB.ListGiftPacks(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Pack, 0, len(packs))
	for _, pack := range packs {
		result = append(result, toView(pack))
	}
	return result, nil
}

func (s *Service) Create(ctx context.Context, actorID string, request SaveRequest) (Pack, error) {
	lines, err := normalizeLines(request.Lines)
	if err != nil {
		return Pack{}, err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" || len([]rune(name)) > 40 {
		return Pack{}, apperr.New(apperr.CodeValidationFailed, "礼包名称需为 1-40 个字符").
			WithField("name", "填写一个便于识别的名称")
	}
	now := time.Now().UTC()
	pack := store.GiftPack{
		ID:          store.NewID(),
		Name:        name,
		Description: strings.TrimSpace(request.Description),
		Lines:       lines,
		AutoJoin:    request.AutoJoin,
		OnlyNew:     request.OnlyNew,
		Enabled:     request.Enabled,
		CreatedAt:   now,
		UpdatedAt:   now,
		UpdatedBy:   actorID,
	}
	if err := s.env.DB.CreateGiftPack(ctx, pack); err != nil {
		return Pack{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "gift.create",
		TargetType: "gift_pack",
		TargetID:   pack.ID,
		Detail:     map[string]any{"name": pack.Name, "lines": len(pack.Lines)},
	})
	return toView(pack), nil
}

func (s *Service) Update(ctx context.Context, actorID, id string, request SaveRequest) (Pack, error) {
	existing, err := s.env.DB.GiftPackByID(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	lines, err := normalizeLines(request.Lines)
	if err != nil {
		return Pack{}, err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" || len([]rune(name)) > 40 {
		return Pack{}, apperr.New(apperr.CodeValidationFailed, "礼包名称需为 1-40 个字符").
			WithField("name", "填写一个便于识别的名称")
	}
	existing.Name = name
	existing.Description = strings.TrimSpace(request.Description)
	existing.Lines = lines
	existing.AutoJoin = request.AutoJoin
	existing.OnlyNew = request.OnlyNew
	existing.Enabled = request.Enabled
	existing.UpdatedAt = time.Now().UTC()
	existing.UpdatedBy = actorID
	if err := s.env.DB.UpdateGiftPack(ctx, existing); err != nil {
		return Pack{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "gift.update",
		TargetType: "gift_pack",
		TargetID:   existing.ID,
		Detail:     map[string]any{"name": existing.Name, "auto_join": existing.AutoJoin},
	})
	return toView(existing), nil
}

func (s *Service) Delete(ctx context.Context, actorID, id string) error {
	if err := s.env.DB.DeleteGiftPack(ctx, id); err != nil {
		return err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "gift.delete",
		TargetType: "gift_pack",
		TargetID:   id,
	})
	return nil
}

// Send 把礼包发给指定玩家或全体在线玩家。
func (s *Service) Send(ctx context.Context, actorID, packID string, request SendRequest) (SendResponse, error) {
	pack, err := s.env.DB.GiftPackByID(ctx, packID)
	if err != nil {
		return SendResponse{}, err
	}
	if len(pack.Lines) == 0 {
		return SendResponse{}, apperr.New(apperr.CodeValidationFailed, "礼包内没有指令")
	}
	status, err := s.env.Driver.Inspect(ctx)
	if err != nil || status.State != driver.StateRunning {
		return SendResponse{}, apperr.New(apperr.CodeServerNotRunning, "服务器未运行，无法下发礼包")
	}
	players, err := s.onlinePlayers(ctx)
	if err != nil {
		return SendResponse{}, err
	}
	index := make(map[string]game.Player, len(players))
	order := make([]string, 0, len(players))
	for _, player := range players {
		if player.SteamID == "" {
			continue
		}
		index[player.SteamID] = player
		order = append(order, player.SteamID)
	}

	targets := order
	if !request.All {
		targets = make([]string, 0, len(request.SteamIDs))
		for _, steamID := range request.SteamIDs {
			if _, ok := index[steamID]; ok {
				targets = append(targets, steamID)
			}
		}
	}
	if len(targets) == 0 {
		return SendResponse{}, apperr.New(apperr.CodeValidationFailed, "没有可下发的目标玩家，请确认玩家在线").
			WithField("steam_ids", "至少选择一个在线玩家")
	}
	if len(targets) > maxTargets {
		targets = targets[:maxTargets]
	}

	response := SendResponse{PackID: pack.ID, Results: make([]SendResult, 0, len(targets))}
	for _, steamID := range targets {
		player := index[steamID]
		result := SendResult{SteamID: steamID, Name: player.Name}
		output, sendErr := s.deliver(ctx, pack, player, actorID)
		if sendErr != nil {
			result.Error = sendErr.Error()
		} else {
			result.Sent = true
			result.Output = output
		}
		response.Results = append(response.Results, result)
		if !result.Sent {
			response.Failed++
		}
	}
	response.Total = len(response.Results)
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionGiftSend,
		TargetType: "gift_pack",
		TargetID:   pack.ID,
		Detail: map[string]any{
			"name":    pack.Name,
			"total":   response.Total,
			"failed":  response.Failed,
			"targets": targets,
		},
	})
	return response, nil
}

// AutoJoin 在检测到新玩家进服时自动发放标记了「进服自动发」的礼包。
func (s *Service) AutoJoin(ctx context.Context, steamID string, entityID int, name string) {
	packs, err := s.env.DB.ListGiftPacks(ctx)
	if err != nil {
		return
	}
	player := game.Player{SteamID: steamID, EntityID: entityID, Name: name}
	for _, pack := range packs {
		if !pack.Enabled || !pack.AutoJoin {
			continue
		}
		if delivered, err := s.env.DB.GiftDelivered(ctx, pack.ID, steamID); err == nil && delivered {
			continue
		}
		if pack.OnlyNew {
			if count, err := s.env.DB.PlayerSessionCount(ctx, steamID); err == nil && count > 1 {
				continue
			}
		}
		_, _ = s.deliver(ctx, pack, player, actorAuto)
	}
}

func (s *Service) deliver(ctx context.Context, pack store.GiftPack, player game.Player, actorID string) (string, error) {
	output := make([]string, 0, len(pack.Lines))
	for _, line := range pack.Lines {
		command := expandLine(line, player)
		if command == "" {
			continue
		}
		reply, err := s.env.Telnet.Send(ctx, command)
		if err != nil {
			s.recordDelivery(ctx, pack, player, actorID, false, err.Error())
			return strings.Join(output, "\n"), err
		}
		if failure := game.CommandFailure(reply); failure != "" {
			s.recordDelivery(ctx, pack, player, actorID, false, failure)
			return strings.Join(output, "\n"), apperr.Newf(apperr.CodeGameCommandFailed, "游戏拒绝了指令 %s：%s", command, failure).
				WithDetails(map[string]any{"command": command, "reply": failure})
		}
		output = append(output, strings.TrimSpace(reply))
	}
	s.recordDelivery(ctx, pack, player, actorID, true, "")
	return strings.Join(output, "\n"), nil
}

func (s *Service) recordDelivery(ctx context.Context, pack store.GiftPack, player game.Player, actorID string, sent bool, detail string) {
	_ = s.env.DB.RecordGiftDelivery(ctx, store.GiftDelivery{
		ID:         store.NewID(),
		PackID:     pack.ID,
		SteamID:    player.SteamID,
		PlayerName: player.Name,
		ActorID:    actorID,
		Sent:       sent,
		Detail:     detail,
		CreatedAt:  time.Now().UTC(),
	})
}

func (s *Service) onlinePlayers(ctx context.Context) ([]game.Player, error) {
	output, err := s.env.Telnet.Send(ctx, "lp")
	if err != nil {
		return nil, err
	}
	players, parsed := game.ParsePlayers(output)
	if !parsed {
		return nil, apperr.New(apperr.CodeGameCommandFailed, "无法解析在线玩家列表，请稍后重试")
	}
	return players, nil
}

func expandLine(line string, player game.Player) string {
	entity := player.SteamID
	if player.EntityID > 0 {
		entity = strconv.Itoa(player.EntityID)
	}
	replacer := strings.NewReplacer(
		"{player}", entity,
		"{entity}", entity,
		"{steamid}", player.SteamID,
		"{name}", player.Name,
	)
	return strings.TrimSpace(replacer.Replace(line))
}

func normalizeLines(lines []string) ([]string, error) {
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.ContainsAny(trimmed, "\r\n") {
			return nil, apperr.New(apperr.CodeValidationFailed, "每条指令只能写一行").
				WithField("lines", "指令中不能包含换行")
		}
		if len(trimmed) > maxLineBytes {
			return nil, apperr.Newf(apperr.CodeValidationFailed, "单条指令不能超过 %d 字节", maxLineBytes).
				WithField("lines", "指令过长")
		}
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) == 0 {
		return nil, apperr.New(apperr.CodeValidationFailed, "至少需要一条指令").
			WithField("lines", "例如 give {player} ammo9mmBulletBall 50")
	}
	if len(cleaned) > maxLines {
		return nil, apperr.Newf(apperr.CodeValidationFailed, "一个礼包最多 %d 条指令", maxLines).
			WithField("lines", "拆成多个礼包")
	}
	return cleaned, nil
}

func toView(pack store.GiftPack) Pack {
	return Pack{
		ID:          pack.ID,
		Name:        pack.Name,
		Description: pack.Description,
		Lines:       pack.Lines,
		AutoJoin:    pack.AutoJoin,
		OnlyNew:     pack.OnlyNew,
		Enabled:     pack.Enabled,
		CreatedAt:   pack.CreatedAt.Unix(),
		UpdatedAt:   pack.UpdatedAt.Unix(),
		UpdatedBy:   pack.UpdatedBy,
	}
}
