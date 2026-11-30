package settings

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/steamcmd"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/telnetcfg"
)

const telnetSettingKey = "telnet.runtime"

type Telnet struct {
	Addr     string `json:"addr"`
	Password string `json:"password"`
}

type View struct {
	Driver           string   `json:"driver"`
	DriverEditable   bool     `json:"driver_editable"`
	Telnet           Telnet   `json:"telnet"`
	TelnetEditable   bool     `json:"telnet_editable"`
	SteamCMD         SteamCMD `json:"steamcmd"`
	SteamCMDEditable bool     `json:"steamcmd_editable"`
	Health           Health   `json:"health"`
	HealthEditable   bool     `json:"health_editable"`
	DataDir          string   `json:"data_dir"`
	BackupDir        string   `json:"backup_dir"`
	LogDir           string   `json:"log_dir"`
	Listen           string   `json:"listen"`
}

type SteamCMD struct {
	Path        string `json:"path"`
	AppID       string `json:"app_id"`
	Branch      string `json:"branch"`
	AutoInstall bool   `json:"auto_install"`
}

type Health struct {
	Enabled                bool `json:"enabled"`
	IntervalSeconds        int  `json:"interval_seconds"`
	AutoRestart            bool `json:"auto_restart"`
	MaxRestartAttempts     int  `json:"max_restart_attempts"`
	StartTimeoutSeconds    int  `json:"start_timeout_seconds"`
	ShutdownTimeoutSeconds int  `json:"shutdown_timeout_seconds"`
}

type UpdateRequest struct {
	Telnet Telnet `json:"telnet"`
}

type Service struct {
	env *env.Env
}

func New(environment *env.Env) *Service {
	return &Service{env: environment}
}

func (s *Service) Get(ctx context.Context) (View, error) {
	telnet := Telnet{Addr: s.env.Config.Telnet.Addr, Password: s.env.Config.Telnet.Password}
	if raw, err := s.env.DB.Setting(ctx, telnetSettingKey); err == nil && raw != "" {
		var stored Telnet
		if err := json.Unmarshal([]byte(raw), &stored); err == nil {
			if stored.Addr != "" {
				telnet.Addr = stored.Addr
			}
			if stored.Password != "" {
				telnet.Password = stored.Password
			}
		}
	}
	return View{
		Driver:         s.env.Config.Driver.Kind,
		DriverEditable: false,
		Telnet:         telnet,
		TelnetEditable: true,
		SteamCMD: SteamCMD{
			Path:        s.env.Config.SteamCMD.Path,
			AppID:       s.env.Config.SteamCMD.AppID,
			Branch:      s.env.Config.SteamCMD.Branch,
			AutoInstall: s.env.Config.SteamCMD.AutoInstall,
		},
		SteamCMDEditable: false,
		Health: Health{
			Enabled:                s.env.Config.Health.Enabled,
			IntervalSeconds:        int(s.env.Config.Health.Interval.Value().Seconds()),
			AutoRestart:            s.env.Config.Health.AutoRestart,
			MaxRestartAttempts:     s.env.Config.Health.MaxRestartAttempts,
			StartTimeoutSeconds:    int(s.env.Config.Health.StartTimeout.Value().Seconds()),
			ShutdownTimeoutSeconds: int(s.env.Config.Health.ShutdownTimeout.Value().Seconds()),
		},
		HealthEditable: false,
		DataDir:        s.env.DataDir,
		BackupDir:      s.env.BackupDir,
		LogDir:         s.env.LogDir,
		Listen:         s.env.Config.Listen,
	}, nil
}

func (s *Service) UpdateTelnet(ctx context.Context, request UpdateRequest, actorID string) error {
	addr := strings.TrimSpace(request.Telnet.Addr)
	if addr == "" {
		return apperr.New(apperr.CodeValidationFailed, "Telnet 地址不能为空").WithField("telnet.addr", "不能为空")
	}
	parts := strings.Split(addr, ":")
	if len(parts) != 2 {
		return apperr.New(apperr.CodeValidationFailed, "Telnet 地址格式应为 host:port").WithField("telnet.addr", "格式应为 host:port")
	}
	port, err := strconv.Atoi(parts[1])
	if err != nil || port < 1 || port > 65535 {
		return apperr.New(apperr.CodeValidationFailed, "Telnet 端口不合法").WithField("telnet.addr", "端口应为 1-65535")
	}
	stored := Telnet{Addr: addr, Password: request.Telnet.Password}
	raw, err := json.Marshal(stored)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "序列化 Telnet 配置失败", err)
	}
	if err := s.env.DB.SetSetting(ctx, telnetSettingKey, string(raw), actorID, time.Now().UTC()); err != nil {
		return err
	}
	s.env.Telnet.Reconfigure(addr, request.Telnet.Password)
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "settings",
		TargetID:   "telnet",
		Detail:     map[string]any{"addr": addr},
	})
}

type TelnetSetup struct {
	Enabled      bool   `json:"enabled"`
	Addr         string `json:"addr"`
	Port         int    `json:"port"`
	PasswordSet  bool   `json:"password_set"`
	Generated    bool   `json:"generated_password"`
	NeedsRestart bool   `json:"needs_restart"`
	ConfigPath   string `json:"config_path"`
}

func (s *Service) EnableTelnet(ctx context.Context, actorID string, port int) (TelnetSetup, error) {
	result, err := telnetcfg.Ensure(ctx, s.env, actorID, port)
	if err != nil {
		return TelnetSetup{}, err
	}
	return TelnetSetup{
		Enabled:      result.Enabled,
		Addr:         result.Addr,
		Port:         result.Port,
		PasswordSet:  result.PasswordSet,
		Generated:    result.Generated,
		NeedsRestart: result.Changed,
		ConfigPath:   result.ConfigPath,
	}, nil
}

type SteamCMDStatus struct {
	State       string `json:"state"`
	Source      string `json:"source"`
	Path        string `json:"path"`
	Platform    string `json:"platform"`
	Arch        string `json:"arch"`
	Supported   bool   `json:"supported"`
	DownloadURL string `json:"download_url"`
}

func (s *Service) SteamCMDStatus(ctx context.Context) SteamCMDStatus {
	result := steamcmd.Detect(s.env.DataDir, s.env.Config.SteamCMD.Path)
	status := SteamCMDStatus{
		State:       "not_found",
		Source:      result.Source,
		Path:        result.Path,
		Platform:    runtime.GOOS,
		Arch:        runtime.GOARCH,
		Supported:   runtime.GOARCH == "amd64" || runtime.GOARCH == "386",
		DownloadURL: steamcmd.DownloadURL(s.env.Config.SteamCMD.DownloadMirror),
	}
	if result.Found {
		status.State = "ready"
	}
	if !status.Supported {
		status.State = "unsupported"
	}
	return status
}

type SteamCMDInstallResult struct {
	Installed bool   `json:"installed"`
	Skipped   bool   `json:"skipped"`
	Path      string `json:"path,omitempty"`
	Source    string `json:"source,omitempty"`
	JobID     string `json:"job_id,omitempty"`
	Accepted  bool   `json:"accepted"`
}

func (s *Service) InstallSteamCMD(ctx context.Context, actorID string, force bool) (SteamCMDInstallResult, error) {
	detected := steamcmd.Detect(s.env.DataDir, s.env.Config.SteamCMD.Path)
	if detected.Found && !force {
		return SteamCMDInstallResult{
			Installed: true,
			Skipped:   true,
			Path:      detected.Path,
			Source:    detected.Source,
		}, nil
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" {
		return SteamCMDInstallResult{}, apperr.Newf(apperr.CodePlatformUnsupported, "当前架构 %s 不支持 x86 服务端，请准备 box64 环境", runtime.GOARCH)
	}
	job, err := s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeSteamCmd,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			reporter.Report(1, "准备下载 SteamCMD")
			reporter.Log("开始安装 SteamCMD 到 " + s.env.DataDir)
			path, err := steamcmd.Install(runCtx, s.env.DataDir, s.env.Config.SteamCMD.DownloadMirror, func(percent int, message string) {
				reporter.Report(percent, message)
			}, func(line string) {
				reporter.Log(line)
			})
			if err != nil {
				return nil, err
			}
			_ = s.env.Audit.Record(runCtx, audit.Entry{
				ActorID:    actorID,
				Action:     "settings.steamcmd_install",
				TargetType: "steamcmd",
				TargetID:   path,
			})
			return map[string]any{"path": path}, nil
		},
	})
	if err != nil {
		return SteamCMDInstallResult{}, err
	}
	return SteamCMDInstallResult{JobID: job.ID, Accepted: true}, nil
}

func (s *Service) LoadTelnet(ctx context.Context) Telnet {
	view, err := s.Get(ctx)
	if err != nil {
		return Telnet{Addr: s.env.Config.Telnet.Addr, Password: s.env.Config.Telnet.Password}
	}
	return view.Telnet
}

const publicStatusKey = "public.status"

// PublicStatus 是只读状态页的开关与访问令牌。
type PublicStatus struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
	Title   string `json:"title"`
}

// PublicStatus 读取状态页配置；首次访问时生成令牌并落库。
func (s *Service) PublicStatus(ctx context.Context) (PublicStatus, error) {
	config := PublicStatus{Title: "服务器状态"}
	raw, err := s.env.DB.Setting(ctx, publicStatusKey)
	if err == nil && raw != "" {
		if decodeErr := json.Unmarshal([]byte(raw), &config); decodeErr != nil {
			config = PublicStatus{Title: "服务器状态"}
		}
	}
	if config.Title == "" {
		config.Title = "服务器状态"
	}
	if config.Token == "" {
		token, genErr := randomToken()
		if genErr != nil {
			return config, apperr.Wrap(apperr.CodeInternal, "生成访问令牌失败", genErr)
		}
		config.Token = token
		payload, _ := json.Marshal(config)
		_ = s.env.DB.SetSetting(ctx, publicStatusKey, string(payload), "system", time.Now().UTC())
	}
	return config, nil
}

// SavePublicStatus 保存开关与标题，令牌保持不变。
func (s *Service) SavePublicStatus(ctx context.Context, actorID string, request PublicStatus) (PublicStatus, error) {
	current, err := s.PublicStatus(ctx)
	if err != nil {
		return PublicStatus{}, err
	}
	title := strings.TrimSpace(request.Title)
	if title == "" {
		title = current.Title
	}
	if len([]rune(title)) > 40 {
		return PublicStatus{}, apperr.New(apperr.CodeValidationFailed, "页面标题最多 40 个字符").WithField("title", "缩短标题")
	}
	current.Enabled = request.Enabled
	current.Title = title
	payload, err := json.Marshal(current)
	if err != nil {
		return PublicStatus{}, apperr.Wrap(apperr.CodeInternal, "序列化状态页配置失败", err)
	}
	if err := s.env.DB.SetSetting(ctx, publicStatusKey, string(payload), actorID, time.Now().UTC()); err != nil {
		return PublicStatus{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "public_status",
		Detail:     map[string]any{"enabled": current.Enabled, "title": current.Title},
	})
	return current, nil
}

// RotatePublicToken 重新生成访问令牌，旧链接立即失效。
func (s *Service) RotatePublicToken(ctx context.Context, actorID string) (PublicStatus, error) {
	current, err := s.PublicStatus(ctx)
	if err != nil {
		return PublicStatus{}, err
	}
	token, err := randomToken()
	if err != nil {
		return PublicStatus{}, apperr.Wrap(apperr.CodeInternal, "生成访问令牌失败", err)
	}
	current.Token = token
	payload, _ := json.Marshal(current)
	if err := s.env.DB.SetSetting(ctx, publicStatusKey, string(payload), actorID, time.Now().UTC()); err != nil {
		return PublicStatus{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "public_status",
		Detail:     map[string]any{"rotated": true},
	})
	return current, nil
}

func randomToken() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}
