package configsvc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

type Response struct {
	Path     string                   `json:"path"`
	Hash     string                   `json:"hash"`
	Revision string                   `json:"revision"`
	Groups   []servercfg.GroupView    `json:"groups"`
	Unknown  []servercfg.UnknownField `json:"unknown"`
}

type PatchResult struct {
	Hash           string   `json:"hash"`
	Applied        []string `json:"applied"`
	NeedsRestart   bool     `json:"needs_restart"`
	PendingRestart bool     `json:"pending_restart"`
}

type Service struct {
	env *env.Env
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) Get(ctx context.Context) (Response, error) {
	document, err := s.load()
	if err != nil {
		return Response{}, err
	}
	schema, err := servercfg.LoadSchema()
	if err != nil {
		return Response{}, err
	}
	groups, unknown := schema.Render(document)
	return Response{
		Path:     document.Path,
		Hash:     document.Hash,
		Revision: document.Hash[:12],
		Groups:   groups,
		Unknown:  unknown,
	}, nil
}

func (s *Service) Raw(ctx context.Context) ([]byte, error) {
	document, err := s.load()
	if err != nil {
		return nil, err
	}
	return document.Bytes, nil
}

func (s *Service) Patch(ctx context.Context, changes map[string]string, expectedHash, actorID string) (PatchResult, error) {
	if len(changes) == 0 {
		return PatchResult{}, apperr.New(apperr.CodeValidationFailed, "没有需要保存的配置项")
	}
	document, err := s.load()
	if err != nil {
		return PatchResult{}, err
	}
	schema, err := servercfg.LoadSchema()
	if err != nil {
		return PatchResult{}, err
	}
	filtered := make(map[string]string, len(changes))
	redacted := make(map[string]string, len(changes))
	for key, value := range changes {
		field, known := schema.Field(key)
		if known && field.Type == "password" && value == "" {
			continue
		}
		filtered[key] = value
		if known && field.Type == "password" {
			redacted[key] = "***"
			continue
		}
		redacted[key] = value
	}
	if len(filtered) == 0 {
		return PatchResult{}, apperr.New(apperr.CodeValidationFailed, "没有需要保存的配置项")
	}
	if err := schema.Validate(filtered); err != nil {
		return PatchResult{}, err
	}
	if err := validateCrossField(filtered); err != nil {
		return PatchResult{}, err
	}
	patched, changed, err := document.Patch(filtered, expectedHash)
	if err != nil {
		return PatchResult{}, err
	}
	if !changed {
		return PatchResult{Hash: document.Hash, Applied: []string{}, NeedsRestart: false}, nil
	}
	path := document.Path
	if err := s.env.Platform.AtomicWrite(path, patched, 0o644); err != nil {
		return PatchResult{}, err
	}
	reloaded, err := servercfg.Load(path)
	if err != nil {
		return PatchResult{}, err
	}
	applied := make([]string, 0, len(filtered))
	for key := range filtered {
		applied = append(applied, key)
	}
	detail := map[string]any{"changed": redacted, "keys": applied}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionConfigUpdate,
		TargetType: "config",
		TargetID:   path,
		Detail:     detail,
	})
	_ = s.env.DB.SetSetting(ctx, "server.pending_restart", "1", actorID, time.Now().UTC())
	return PatchResult{
		Hash:           reloaded.Hash,
		Applied:        applied,
		NeedsRestart:   true,
		PendingRestart: true,
	}, nil
}

// Sandbox 返回当前 serverconfig.xml 里 SandboxCode 的解析视图。
func (s *Service) Sandbox(ctx context.Context) (servercfg.SandboxView, error) {
	document, err := s.load()
	if err != nil {
		return servercfg.SandboxView{}, err
	}
	meta, err := servercfg.LoadSandboxMeta()
	if err != nil {
		return servercfg.SandboxView{}, err
	}
	code, _ := document.Get(servercfg.SandboxKey)
	view, err := meta.RenderSandbox(code)
	if err != nil {
		return servercfg.SandboxView{}, err
	}
	return view, nil
}

// PatchSandbox 在现有 SandboxCode 基础上应用改动并写回文件。
func (s *Service) PatchSandbox(ctx context.Context, changes map[string]int, expectedHash, actorID string) (PatchResult, error) {
	if len(changes) == 0 {
		return PatchResult{}, apperr.New(apperr.CodeValidationFailed, "没有需要保存的沙盒选项")
	}
	document, err := s.load()
	if err != nil {
		return PatchResult{}, err
	}
	current, exists := document.Get(servercfg.SandboxKey)
	if !exists {
		return PatchResult{}, apperr.New(apperr.CodeConfigInvalid,
			"当前 serverconfig.xml 没有 SandboxCode 字段，该服务端版本可能低于 1.0，请改用旧版玩法配置")
	}
	meta, err := servercfg.LoadSandboxMeta()
	if err != nil {
		return PatchResult{}, err
	}
	encoded, err := meta.ApplySandboxChanges(current, changes)
	if err != nil {
		return PatchResult{}, err
	}
	if encoded == current {
		return PatchResult{Hash: document.Hash, Applied: []string{}}, nil
	}
	result, err := s.Patch(ctx, map[string]string{servercfg.SandboxKey: encoded}, expectedHash, actorID)
	if err != nil {
		return PatchResult{}, err
	}
	applied := make([]string, 0, len(changes))
	for key := range changes {
		applied = append(applied, key)
	}
	result.Applied = applied
	return result, nil
}

func (s *Service) Snapshot(ctx context.Context) ([]byte, string, error) {
	document, err := s.load()
	if err != nil {
		return nil, "", err
	}
	return document.Bytes, document.Hash, nil
}

func (s *Service) Schema() (*servercfg.Schema, error) {
	return servercfg.LoadSchema()
}

func (s *Service) Baseline(ctx context.Context) ([]byte, string, error) {
	path := filepath.Join(s.env.DataDir, "config.baseline.xml")
	if raw, err := os.ReadFile(path); err == nil {
		document, err := servercfg.Parse(raw)
		if err != nil {
			return nil, "", err
		}
		return raw, document.Hash, nil
	}
	current, err := s.Raw(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := s.env.Platform.AtomicWrite(path, current, 0o600); err != nil {
		return nil, "", err
	}
	return current, servercfg.Hash(current), nil
}

func (s *Service) Revert(ctx context.Context, scope, group, expectedHash, actorID string) (PatchResult, error) {
	baseline, _, err := s.Baseline(ctx)
	if err != nil {
		return PatchResult{}, err
	}
	current, err := s.load()
	if err != nil {
		return PatchResult{}, err
	}
	if expectedHash != "" && expectedHash != current.Hash {
		return PatchResult{}, apperr.New(apperr.CodeConfigStale, "配置文件已被外部修改，请刷新后重试").
			WithDetails(map[string]any{"current_hash": current.Hash})
	}
	var patched []byte
	switch scope {
	case "all":
		patched = baseline
	case "group":
		schema, err := servercfg.LoadSchema()
		if err != nil {
			return PatchResult{}, err
		}
		if _, exists := schema.Group(group); !exists {
			return PatchResult{}, apperr.New(apperr.CodeValidationFailed, "配置分组不存在").WithField("group", "未知分组")
		}
		document, err := servercfg.Parse(baseline)
		if err != nil {
			return PatchResult{}, err
		}
		changes := make(map[string]string)
		for _, field := range schema.Fields {
			if field.Group != group {
				continue
			}
			if value, exists := document.Get(field.Key); exists {
				changes[field.Key] = value
			}
		}
		if len(changes) == 0 {
			return PatchResult{Hash: current.Hash, Applied: []string{}}, nil
		}
		result, _, err := current.Patch(changes, "")
		if err != nil {
			return PatchResult{}, err
		}
		patched = result
	default:
		return PatchResult{}, apperr.New(apperr.CodeValidationFailed, "恢复范围只能是 all 或 group").WithField("scope", "all 或 group")
	}
	if servercfg.Hash(patched) == current.Hash {
		return PatchResult{Hash: current.Hash, Applied: []string{}}, nil
	}
	if err := s.env.Platform.AtomicWrite(current.Path, patched, 0o644); err != nil {
		return PatchResult{}, err
	}
	reloaded, err := servercfg.Load(current.Path)
	if err != nil {
		return PatchResult{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionConfigUpdate,
		TargetType: "config",
		TargetID:   current.Path,
		Detail:     map[string]any{"operation": "revert", "scope": scope, "group": group},
	})
	_ = s.env.DB.SetSetting(ctx, "server.pending_restart", "1", actorID, time.Now().UTC())
	return PatchResult{
		Hash:           reloaded.Hash,
		Applied:        []string{scope},
		NeedsRestart:   true,
		PendingRestart: true,
	}, nil
}

type PresetView struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Description string            `json:"description"`
	Changes     map[string]string `json:"changes"`
}

type PresetResult struct {
	Hash           string   `json:"hash"`
	Applied        []string `json:"applied"`
	Skipped        []string `json:"skipped"`
	NeedsRestart   bool     `json:"needs_restart"`
	PendingRestart bool     `json:"pending_restart"`
}

type TemplateInfo struct {
	Available  bool   `json:"available"`
	SourcePath string `json:"source_path"`
	TargetPath string `json:"target_path"`
}

func (s *Service) Presets() ([]PresetView, error) {
	presets, err := servercfg.LoadPresets()
	if err != nil {
		return nil, err
	}
	views := make([]PresetView, 0, len(presets))
	for _, preset := range presets {
		views = append(views, PresetView{
			Key:         preset.Key,
			Label:       preset.Label,
			Description: preset.Description,
			Changes:     preset.Changes,
		})
	}
	return views, nil
}

func (s *Service) ApplyPreset(ctx context.Context, presetKey, expectedHash, actorID string) (PresetResult, error) {
	preset, found, err := servercfg.FindPreset(presetKey)
	if err != nil {
		return PresetResult{}, err
	}
	if !found {
		return PresetResult{}, apperr.New(apperr.CodeNotFound, "开服预设不存在").WithField("preset", presetKey)
	}
	document, err := s.load()
	if err != nil {
		return PresetResult{}, err
	}
	result := PresetResult{Applied: []string{}, Skipped: []string{}}
	changes := make(map[string]string, len(preset.Changes)+1)
	for _, key := range preset.Keys() {
		if _, exists := document.Get(key); !exists {
			result.Skipped = append(result.Skipped, key)
			continue
		}
		changes[key] = preset.Changes[key]
	}
	if len(preset.Sandbox) > 0 {
		current, exists := document.Get(servercfg.SandboxKey)
		if !exists {
			result.Skipped = append(result.Skipped, servercfg.SandboxKey)
		} else {
			meta, err := servercfg.LoadSandboxMeta()
			if err != nil {
				return PresetResult{}, err
			}
			encoded, err := meta.ApplySandboxChanges(current, preset.Sandbox)
			if err != nil {
				return PresetResult{}, err
			}
			changes[servercfg.SandboxKey] = encoded
			result.Applied = append(result.Applied, preset.SandboxKeys()...)
		}
	}
	if len(changes) == 0 {
		return PresetResult{}, apperr.New(apperr.CodeConfigInvalid,
			"当前 serverconfig.xml 里没有这套预设涉及的配置项，可能服务端版本已把它们移出文件，请手工确认后再改")
	}
	patched, err := s.Patch(ctx, changes, expectedHash, actorID)
	if err != nil {
		return PresetResult{}, err
	}
	result.Hash = patched.Hash
	result.NeedsRestart = patched.NeedsRestart
	result.PendingRestart = patched.PendingRestart
	for _, key := range patched.Applied {
		if key == servercfg.SandboxKey {
			continue
		}
		result.Applied = append(result.Applied, key)
	}
	return result, nil
}

func (s *Service) Template(ctx context.Context) TemplateInfo {
	source := filepath.Join(s.env.DataDir, "config.baseline.xml")
	_, err := os.Stat(source)
	return TemplateInfo{
		Available:  err == nil,
		SourcePath: source,
		TargetPath: s.env.Driver.Paths().ConfigFile,
	}
}

func (s *Service) CreateFromTemplate(ctx context.Context, actorID string) (PatchResult, error) {
	target := s.env.Driver.Paths().ConfigFile
	if _, err := os.Stat(target); err == nil {
		return PatchResult{}, apperr.New(apperr.CodeConflict, "配置文件已存在，不需要再创建")
	}
	source := filepath.Join(s.env.DataDir, "config.baseline.xml")
	raw, err := os.ReadFile(source)
	if err != nil {
		return PatchResult{}, apperr.New(apperr.CodeNotFound,
			"面板还没有保存过配置基线，无法创建；请先安装服务端，让官方 serverconfig.xml 就位")
	}
	document, err := servercfg.Parse(raw)
	if err != nil {
		return PatchResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return PatchResult{}, apperr.Wrap(apperr.CodeInternal, "创建安装目录失败", err)
	}
	if err := s.env.Platform.AtomicWrite(target, raw, 0o644); err != nil {
		return PatchResult{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionConfigUpdate,
		TargetType: "config",
		TargetID:   target,
		Detail:     map[string]any{"operation": "create_from_baseline", "source": source},
	})
	return PatchResult{Hash: document.Hash, Applied: []string{"baseline"}}, nil
}

func (s *Service) load() (*servercfg.Document, error) {
	path := s.env.Driver.Paths().ConfigFile
	document, err := servercfg.Load(path)
	if err != nil {
		return nil, err
	}
	return document, nil
}

func validateCrossField(values map[string]string) error {
	ports := map[string]string{}
	for _, key := range []string{"ServerPort", "TelnetPort", "WebDashboardPort"} {
		if value, ok := values[key]; ok {
			ports[key] = value
		}
	}
	seen := map[string]string{}
	for key, value := range ports {
		if other, exists := seen[value]; exists {
			return apperr.Newf(apperr.CodeConfigInvalid, "%s 与 %s 端口冲突", key, other).
				WithDetails(map[string]any{"fields": map[string]string{key: "端口不能与其他服务冲突"}})
		}
		seen[value] = key
	}
	return nil
}

func RedactValues(values map[string]string) map[string]string {
	result := make(map[string]string, len(values))
	for key, value := range values {
		if strings.Contains(strings.ToLower(key), "password") {
			result[key] = "***"
			continue
		}
		result[key] = value
	}
	return result
}
