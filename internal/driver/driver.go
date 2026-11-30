package driver

import (
	"context"
	"time"
)

type State string

const (
	StateUnknown    State = "unknown"
	StateInstalling State = "installing"
	StateStopped    State = "stopped"
	StateStarting   State = "starting"
	StateRunning    State = "running"
	StateStopping   State = "stopping"
	StateUpdating   State = "updating"
	StateCrashed    State = "crashed"
)

var transitions = map[State][]State{
	StateUnknown:    {StateStopped, StateRunning, StateCrashed},
	StateStopped:    {StateInstalling, StateStarting},
	StateInstalling: {StateStopped, StateCrashed},
	StateStarting:   {StateRunning, StateCrashed, StateStopping},
	StateRunning:    {StateStopping, StateUpdating, StateCrashed},
	StateStopping:   {StateStopped, StateCrashed},
	StateUpdating:   {StateStopped, StateCrashed},
	StateCrashed:    {StateStarting, StateInstalling, StateStopped},
}

func (s State) CanTransitionTo(target State) bool {
	for _, allowed := range transitions[s] {
		if allowed == target {
			return true
		}
	}
	return false
}

func (s State) IsRunning() bool {
	return s == StateRunning || s == StateStarting || s == StateUpdating
}

type Status struct {
	State     State
	PID       int
	StartedAt time.Time
	Version   string
	Installed bool
	Healthy   bool
	Reason    string
}

type Paths struct {
	InstallDir      string
	ConfigFile      string
	ModsDir         string
	DisabledModsDir string
	SavesDir        string
	LogDir          string
}

type Capabilities struct {
	CanUpdate        bool
	CanAttach        bool
	CanStreamLogs    bool
	CanMetrics       bool
	ManageModsByFS   bool
	RestartOwnedByUs bool
}

type LogLine struct {
	TS     time.Time
	Source string
	Line   string
}

type Metrics struct {
	CPUPercent float64
	MemUsed    uint64
	MemTotal   uint64
	SwapUsed   uint64
	SwapTotal  uint64
	DiskUsed   uint64
	DiskTotal  uint64
	HostCPU    float64
	HostMem    uint64
}

type InstallParams struct {
	Branch string
}

type UpdateParams struct {
	Branch   string
	Validate bool
}

type StopOptions struct {
	Force bool
}

type StopResult struct {
	Forced   bool
	Degraded bool
	Duration time.Duration
}

type Progress func(percent int, message string)

type Driver interface {
	Kind() string
	Capabilities() Capabilities
	Paths() Paths

	Inspect(ctx context.Context) (Status, error)
	Attach(ctx context.Context) (Status, error)
	Install(ctx context.Context, params InstallParams, progress Progress) error
	Update(ctx context.Context, params UpdateParams, progress Progress) error
	Start(ctx context.Context) error
	Stop(ctx context.Context, options StopOptions) (StopResult, error)
	StreamLogs(ctx context.Context) (<-chan LogLine, error)
	Metrics(ctx context.Context) (Metrics, error)
}
