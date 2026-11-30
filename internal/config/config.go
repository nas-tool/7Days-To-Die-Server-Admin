package config

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"gopkg.in/yaml.v3"
)

type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	parsed, err := time.ParseDuration(strings.TrimSpace(node.Value))
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

func (d Duration) Value() time.Duration {
	return time.Duration(d)
}

type Config struct {
	Listen        string          `yaml:"listen"`
	DataDir       string          `yaml:"dataDir"`
	PublicBaseURL string          `yaml:"publicBaseURL"`
	GitHubRepo    string          `yaml:"githubRepo"`
	TrustProxy    bool            `yaml:"trustProxy"`
	LogLevel      string          `yaml:"logLevel"`
	Bootstrap     BootstrapConfig `yaml:"bootstrap"`
	Session       SessionConfig   `yaml:"session"`
	Lifecycle     LifecycleConfig `yaml:"lifecycle"`
	Driver        DriverConfig    `yaml:"driver"`
	Telnet        TelnetConfig    `yaml:"telnet"`
	SteamCMD      SteamCMDConfig  `yaml:"steamcmd"`
	Backup        BackupConfig    `yaml:"backup"`
	Health        HealthConfig    `yaml:"health"`
	Log           LogConfig       `yaml:"log"`
}

type BootstrapConfig struct {
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"passwordFile"`
}

type SessionConfig struct {
	CookieName  string   `yaml:"cookieName"`
	TTL         Duration `yaml:"ttl"`
	RememberTTL Duration `yaml:"rememberTTL"`
	Secure      bool     `yaml:"secure"`
}

type LifecycleConfig struct {
	StopGameOnExit       bool `yaml:"stopGameOnExit"`
	AutoStartOnPanelBoot bool `yaml:"autoStartOnPanelBoot"`
}

type DriverConfig struct {
	Kind   string       `yaml:"kind"`
	Native NativeConfig `yaml:"native"`
}

type NativeConfig struct {
	InstallDir  string   `yaml:"installDir"`
	UserDataDir string   `yaml:"userDataDir"`
	Executable  string   `yaml:"executable"`
	ExtraArgs   []string `yaml:"extraArgs"`
}

type TelnetConfig struct {
	Addr           string   `yaml:"addr"`
	Password       string   `yaml:"password"`
	PasswordFile   string   `yaml:"passwordFile"`
	DialTimeout    Duration `yaml:"dialTimeout"`
	CommandTimeout Duration `yaml:"commandTimeout"`
}

type SteamCMDConfig struct {
	Path               string `yaml:"path"`
	AutoInstall        bool   `yaml:"autoInstall"`
	DownloadMirror     string `yaml:"downloadMirror"`
	AppID              string `yaml:"appID"`
	Branch             string `yaml:"branch"`
	AutoUpdate         bool   `yaml:"autoUpdate"`
	UpdateCron         string `yaml:"updateCron"`
	BackupBeforeUpdate bool   `yaml:"backupBeforeUpdate"`
}

type BackupConfig struct {
	Dir              string `yaml:"dir"`
	Keep             int    `yaml:"keep"`
	Schedule         string `yaml:"schedule"`
	StopBeforeBackup bool   `yaml:"stopBeforeBackup"`
	SaveWaitSeconds  int    `yaml:"saveWaitSeconds"`
}

type HealthConfig struct {
	Enabled            bool     `yaml:"enabled"`
	Interval           Duration `yaml:"interval"`
	AutoRestart        bool     `yaml:"autoRestart"`
	MaxRestartAttempts int      `yaml:"maxRestartAttempts"`
	RestartBackoff     Duration `yaml:"restartBackoff"`
	StartTimeout       Duration `yaml:"startTimeout"`
	ShutdownTimeout    Duration `yaml:"shutdownTimeout"`
}

type LogConfig struct {
	RingSize    int  `yaml:"ringSize"`
	FileEnabled bool `yaml:"fileEnabled"`
	RetainDays  int  `yaml:"retainDays"`
}

func Defaults() Config {
	return Config{
		Listen:     "127.0.0.1:7777",
		DataDir:    "./data",
		LogLevel:   "info",
		GitHubRepo: "nas-tool/7Days-To-Die-Server-Admin",
		Bootstrap: BootstrapConfig{
			Username: "admin",
		},
		Session: SessionConfig{
			CookieName:  "sid",
			TTL:         Duration(168 * time.Hour),
			RememberTTL: Duration(720 * time.Hour),
		},
		Driver: DriverConfig{Kind: "native"},
		Telnet: TelnetConfig{
			Addr:           "127.0.0.1:8081",
			DialTimeout:    Duration(5 * time.Second),
			CommandTimeout: Duration(10 * time.Second),
		},
		SteamCMD: SteamCMDConfig{
			AutoInstall: true,
			AppID:       "294420",
			UpdateCron:  "0 5 * * *",
		},
		Backup: BackupConfig{
			Keep:            14,
			Schedule:        "0 4 * * *",
			SaveWaitSeconds: 20,
		},
		Health: HealthConfig{
			Enabled:            true,
			Interval:           Duration(15 * time.Second),
			AutoRestart:        true,
			MaxRestartAttempts: 3,
			RestartBackoff:     Duration(30 * time.Second),
			StartTimeout:       Duration(180 * time.Second),
			ShutdownTimeout:    Duration(60 * time.Second),
		},
		Log: LogConfig{RingSize: 5000, FileEnabled: true, RetainDays: 7},
	}
}

func Load(path string) (*Config, error) {
	return load(path, os.LookupEnv)
}

func load(path string, lookup func(string) (string, bool)) (*Config, error) {
	cfg := Defaults()
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, apperr.Wrap(apperr.CodeValidationFailed, "failed to read config file", err).WithField("config", path)
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return nil, apperr.Wrap(apperr.CodeValidationFailed, "invalid config file", err).WithField("config", path)
		}
	}
	if err := applyEnv(&cfg, lookup); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) Validate() error {
	fields := map[string]string{}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		fields["listen"] = "must be host:port"
	}
	if strings.TrimSpace(c.DataDir) == "" {
		fields["dataDir"] = "must not be empty"
	}
	if c.Driver.Kind != "native" {
		fields["driver.kind"] = "only native is supported"
	}
	if _, err := strconv.Atoi(c.SteamCMD.AppID); err != nil {
		fields["steamcmd.appID"] = "must be a number"
	}
	if c.Backup.Keep < 1 {
		fields["backup.keep"] = "must keep at least one backup"
	}
	if c.Health.Interval.Value() < time.Second {
		fields["health.interval"] = "must be at least 1s"
	}
	if c.Health.StartTimeout.Value() < 10*time.Second {
		fields["health.startTimeout"] = "must be at least 10s"
	}
	if c.Session.TTL.Value() <= 0 {
		fields["session.ttl"] = "must be greater than 0"
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		fields["logLevel"] = "must be one of debug/info/warn/error"
	}
	if len(fields) > 0 {
		return apperr.New(apperr.CodeValidationFailed, "configuration validation failed").WithDetails(map[string]any{"fields": fields})
	}
	return nil
}

func (c *Config) ResolveDefaults() {
	if strings.TrimSpace(c.Driver.Native.InstallDir) == "" {
		c.Driver.Native.InstallDir = filepath.Join(c.DataDir, "server")
	}
}

func (c *Config) AbsDataDir() (string, error) {
	return filepath.Abs(c.DataDir)
}

func (c *Config) DatabasePath() (string, error) {
	dir, err := c.AbsDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "panel.db"), nil
}

func applyEnv(c *Config, lookup func(string) (string, bool)) error {
	stringFields := []struct {
		key    string
		target *string
	}{
		{"SEVEN_DAYS_ADMIN_LISTEN", &c.Listen},
		{"SEVEN_DAYS_ADMIN_DATA_DIR", &c.DataDir},
		{"SEVEN_DAYS_ADMIN_BOOTSTRAP_USERNAME", &c.Bootstrap.Username},
		{"SEVEN_DAYS_ADMIN_BOOTSTRAP_PASSWORD", &c.Bootstrap.Password},
		{"SEVEN_DAYS_ADMIN_BOOTSTRAP_PASSWORD_FILE", &c.Bootstrap.PasswordFile},
		{"SEVEN_DAYS_ADMIN_PUBLIC_BASE_URL", &c.PublicBaseURL},
		{"SEVEN_DAYS_ADMIN_GITHUB_REPO", &c.GitHubRepo},
		{"SEVEN_DAYS_ADMIN_LOG_LEVEL", &c.LogLevel},
		{"SEVEN_DAYS_ADMIN_DRIVER_KIND", &c.Driver.Kind},
		{"SEVEN_DAYS_ADMIN_DRIVER_NATIVE_INSTALL_DIR", &c.Driver.Native.InstallDir},
		{"SEVEN_DAYS_ADMIN_DRIVER_NATIVE_USER_DATA_DIR", &c.Driver.Native.UserDataDir},
		{"SEVEN_DAYS_ADMIN_DRIVER_NATIVE_EXECUTABLE", &c.Driver.Native.Executable},
		{"SEVEN_DAYS_ADMIN_TELNET_ADDR", &c.Telnet.Addr},
		{"SEVEN_DAYS_ADMIN_TELNET_PASSWORD", &c.Telnet.Password},
		{"SEVEN_DAYS_ADMIN_TELNET_PASSWORD_FILE", &c.Telnet.PasswordFile},
		{"SEVEN_DAYS_ADMIN_STEAMCMD_PATH", &c.SteamCMD.Path},
		{"SEVEN_DAYS_ADMIN_STEAMCMD_APP_ID", &c.SteamCMD.AppID},
		{"SEVEN_DAYS_ADMIN_STEAMCMD_BRANCH", &c.SteamCMD.Branch},
		{"SEVEN_DAYS_ADMIN_BACKUP_DIR", &c.Backup.Dir},
	}
	for _, field := range stringFields {
		if value, ok := lookup(field.key); ok {
			*field.target = value
		}
	}
	boolFields := []struct {
		key    string
		target *bool
	}{
		{"SEVEN_DAYS_ADMIN_TRUST_PROXY", &c.TrustProxy},
		{"SEVEN_DAYS_ADMIN_SESSION_SECURE", &c.Session.Secure},
		{"SEVEN_DAYS_ADMIN_LIFECYCLE_STOP_GAME_ON_EXIT", &c.Lifecycle.StopGameOnExit},
		{"SEVEN_DAYS_ADMIN_STEAMCMD_AUTO_INSTALL", &c.SteamCMD.AutoInstall},
		{"SEVEN_DAYS_ADMIN_HEALTH_AUTO_RESTART", &c.Health.AutoRestart},
	}
	for _, field := range boolFields {
		value, ok := lookup(field.key)
		if !ok {
			continue
		}
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return apperr.Newf(apperr.CodeValidationFailed, "environment variable %s is not a valid boolean", field.key)
		}
		*field.target = parsed
	}
	if value, ok := lookup("SEVEN_DAYS_ADMIN_BACKUP_KEEP"); ok {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return apperr.New(apperr.CodeValidationFailed, "environment variable SEVEN_DAYS_ADMIN_BACKUP_KEEP must be an integer")
		}
		c.Backup.Keep = parsed
	}
	if value, ok := lookup("SEVEN_DAYS_ADMIN_HEALTH_INTERVAL"); ok {
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return apperr.New(apperr.CodeValidationFailed, "environment variable SEVEN_DAYS_ADMIN_HEALTH_INTERVAL must be a valid duration")
		}
		c.Health.Interval = Duration(parsed)
	}
	if c.Telnet.PasswordFile != "" {
		raw, err := os.ReadFile(c.Telnet.PasswordFile)
		if err != nil {
			return apperr.Wrap(apperr.CodeValidationFailed, "failed to read telnet password file", err).WithField("telnet.passwordFile", c.Telnet.PasswordFile)
		}
		c.Telnet.Password = strings.TrimRight(string(raw), "\r\n")
	}
	if c.Bootstrap.PasswordFile != "" {
		raw, err := os.ReadFile(c.Bootstrap.PasswordFile)
		if err != nil {
			return apperr.Wrap(apperr.CodeValidationFailed, "failed to read bootstrap password file", err).WithField("bootstrap.passwordFile", c.Bootstrap.PasswordFile)
		}
		c.Bootstrap.Password = strings.TrimRight(string(raw), "\r\n")
	}
	return nil
}
