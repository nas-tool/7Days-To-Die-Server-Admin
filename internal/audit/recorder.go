package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	ActionLogin          = "auth.login"
	ActionLoginFailed    = "auth.login_failed"
	ActionLogout         = "auth.logout"
	ActionPasswordChange = "auth.password_change"
	ActionSetup          = "setup.initialize"
	ActionServerStart    = "server.start"
	ActionServerStop     = "server.stop"
	ActionServerRestart  = "server.restart"
	ActionServerCrash    = "server.crash"
	ActionConfigUpdate   = "config.update"
	ActionPlayerKick     = "player.kick"
	ActionPlayerCommand  = "player.command"
	ActionGiftSend       = "gift.send"
	ActionConsoleCommand = "console.command"
	ActionModUpload      = "mod.upload"
	ActionBackupCreate   = "backup.create"
	ActionBackupRestore  = "backup.restore"
	ActionSettingsUpdate = "settings.update"
	ActionUserCreate     = "user.create"
	ActionJobsClear      = "jobs.clear_failed"
)

type Entry struct {
	ActorID    string
	ActorName  string
	Action     string
	TargetType string
	TargetID   string
	Detail     map[string]any
	IP         string
	UserAgent  string
	Result     string
	RequestID  string
}

type Recorder struct {
	db    *store.DB
	clock func() time.Time
}

func NewRecorder(db *store.DB, clock func() time.Time) *Recorder {
	if clock == nil {
		clock = time.Now
	}
	return &Recorder{db: db, clock: clock}
}

func (r *Recorder) Record(ctx context.Context, entry Entry) error {
	detail := "{}"
	if len(entry.Detail) > 0 {
		raw, err := json.Marshal(entry.Detail)
		if err != nil {
			return apperr.Wrap(apperr.CodeInternal, "序列化审计详情失败", err)
		}
		detail = string(raw)
	}
	result := entry.Result
	if result == "" {
		result = "ok"
	}
	actorName := entry.ActorName
	if actorName == "" {
		actorName = entry.ActorID
	}
	_, err := r.db.AppendAudit(ctx, store.AuditEntry{
		TS:         r.clock().UTC(),
		ActorID:    entry.ActorID,
		ActorName:  actorName,
		Action:     entry.Action,
		TargetType: entry.TargetType,
		TargetID:   entry.TargetID,
		Detail:     detail,
		IP:         entry.IP,
		UserAgent:  entry.UserAgent,
		Result:     result,
		RequestID:  entry.RequestID,
	})
	return err
}
