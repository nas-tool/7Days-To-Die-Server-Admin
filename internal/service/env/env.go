package env

import (
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type Env struct {
	Config    *config.Config
	DB        *store.DB
	Audit     *audit.Recorder
	Jobs      *jobs.Manager
	Events    *events.Bus
	Driver    driver.Driver
	Telnet    *game.Client
	Platform  platform.Platform
	DataDir   string
	LogDir    string
	BackupDir string
	Version   string
}
