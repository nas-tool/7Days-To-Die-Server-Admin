package telnetcfg

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

const (
	settingKey       = "telnet.runtime"
	defaultPort      = 8081
	minPasswordBytes = 15
)

type Result struct {
	Changed     bool   `json:"changed"`
	Enabled     bool   `json:"enabled"`
	Addr        string `json:"addr"`
	Port        int    `json:"port"`
	PasswordSet bool   `json:"password_set"`
	Generated   bool   `json:"generated_password"`
	ConfigPath  string `json:"config_path"`
}

type storedTelnet struct {
	Addr     string `json:"addr"`
	Password string `json:"password"`
}

func Ensure(ctx context.Context, environment *env.Env, actorID string, port int) (Result, error) {
	if port < 0 || port > 65535 {
		return Result{}, apperr.New(apperr.CodeValidationFailed, "Telnet 端口不合法").WithField("port", "端口应为 1-65535")
	}
	configPath := environment.Driver.Paths().ConfigFile
	document, err := servercfg.Load(configPath)
	if err != nil {
		if apperr.Is(err, apperr.CodeNotFound) {
			return Result{}, apperr.New(apperr.CodeNotFound, "未找到 serverconfig.xml，请先安装游戏服务端或检查安装目录").WithField("config", configPath)
		}
		return Result{}, err
	}
	host := "127.0.0.1"
	if current := environment.Config.Telnet.Addr; current != "" {
		if parsedHost, _, splitErr := net.SplitHostPort(current); splitErr == nil && parsedHost != "" {
			host = parsedHost
		}
	}
	if port == 0 {
		if raw, ok := document.Get("TelnetPort"); ok {
			if parsedPort, convErr := strconv.Atoi(strings.TrimSpace(raw)); convErr == nil && parsedPort > 0 && parsedPort <= 65535 {
				port = parsedPort
			}
		}
	}
	if port == 0 {
		port = defaultPort
	}
	password := ""
	if raw, ok := document.Get("TelnetPassword"); ok {
		password = strings.TrimSpace(raw)
	}
	generated := false
	if len(password) < 8 {
		password, err = randomPassword()
		if err != nil {
			return Result{}, err
		}
		generated = true
	}
	enabled := strings.EqualFold(strings.TrimSpace(valueOr(document, "TelnetEnabled")), "true")
	changes := map[string]string{
		"TelnetEnabled":  "true",
		"TelnetPort":     strconv.Itoa(port),
		"TelnetPassword": password,
	}
	changed := false
	if !enabled || generated {
		patched, patchedChanged, patchErr := document.Patch(changes, document.Hash)
		if patchErr != nil {
			return Result{}, patchErr
		}
		if patchedChanged {
			if writeErr := environment.Platform.AtomicWrite(configPath, patched, 0o644); writeErr != nil {
				return Result{}, writeErr
			}
			changed = true
		}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	reconfigured := environment.Config.Telnet.Addr != addr || environment.Config.Telnet.Password != password
	environment.Config.Telnet.Addr = addr
	environment.Config.Telnet.Password = password
	environment.Telnet.Reconfigure(addr, password)
	if reconfigured {
		if raw, marshalErr := json.Marshal(storedTelnet{Addr: addr, Password: password}); marshalErr == nil {
			_ = environment.DB.SetSetting(ctx, settingKey, string(raw), actorID, time.Now().UTC())
		}
	}
	if changed {
		if err := environment.Audit.Record(ctx, audit.Entry{
			ActorID:    actorID,
			Action:     audit.ActionSettingsUpdate,
			TargetType: "settings",
			TargetID:   "telnet",
			Detail:     map[string]any{"addr": addr, "enabled": true, "generated_password": generated, "config": configPath, "source": "ensure"},
		}); err != nil {
			return Result{}, err
		}
	}
	return Result{
		Changed:     changed,
		Enabled:     true,
		Addr:        addr,
		Port:        port,
		PasswordSet: password != "",
		Generated:   generated,
		ConfigPath:  configPath,
	}, nil
}

func valueOr(document *servercfg.Document, key string) string {
	value, _ := document.Get(key)
	return value
}

func randomPassword() (string, error) {
	raw := make([]byte, minPasswordBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "生成 Telnet 密码失败", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
