package httpapi

import (
	"net/http"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
)

type diskUsageDTO struct {
	Mount  string `json:"mount"`
	Fstype string `json:"fstype"`
	Total  uint64 `json:"total"`
	Used   uint64 `json:"used"`
	Free   uint64 `json:"free"`
}

type resourcesResponse struct {
	Host struct {
		Hostname string `json:"hostname"`
		Platform string `json:"platform"`
		Version  string `json:"platform_version"`
		Kernel   string `json:"kernel"`
		Arch     string `json:"arch"`
		Uptime   uint64 `json:"uptime_seconds"`
	} `json:"host"`
	CPU struct {
		Percent float64 `json:"percent"`
		Cores   int     `json:"cores"`
		Model   string  `json:"model"`
		Load1   float64 `json:"load1"`
		Load5   float64 `json:"load5"`
		Load15  float64 `json:"load15"`
	} `json:"cpu"`
	Memory struct {
		Total     uint64 `json:"total"`
		Used      uint64 `json:"used"`
		Free      uint64 `json:"free"`
		SwapTotal uint64 `json:"swap_total"`
		SwapUsed  uint64 `json:"swap_used"`
	} `json:"memory"`
	Disks []diskUsageDTO `json:"disks"`
	Game  struct {
		State         string  `json:"state"`
		Healthy       bool    `json:"healthy"`
		PID           int     `json:"pid"`
		CPUPercent    float64 `json:"cpu_percent"`
		MemUsed       uint64  `json:"mem_used"`
		UptimeSeconds int64   `json:"uptime_seconds"`
		InstallDir    string  `json:"install_dir"`
	} `json:"game"`
}

func (s *Server) handleSystemResources(w http.ResponseWriter, r *http.Request) {
	response := resourcesResponse{Disks: make([]diskUsageDTO, 0, 4)}

	if info, err := platform.HostInfo(); err == nil {
		response.Host.Hostname = info.Hostname
		response.Host.Platform = info.Platform
		response.Host.Version = info.PlatformVersion
		response.Host.Kernel = info.Kernel
		response.Host.Arch = info.Arch
		response.Host.Uptime = info.Uptime
	}
	if usage, err := platform.CPUUsageInfo(); err == nil {
		response.CPU.Percent = usage.Percent
		response.CPU.Cores = usage.Cores
		response.CPU.Model = usage.Model
		response.CPU.Load1 = usage.Load1
		response.CPU.Load5 = usage.Load5
		response.CPU.Load15 = usage.Load15
	}
	if memory, err := platform.MemoryInfo(); err == nil {
		response.Memory.Total = memory.Total
		response.Memory.Used = memory.Used
		response.Memory.Free = memory.Total - memory.Used
		response.Memory.SwapTotal = memory.SwapTotal
		response.Memory.SwapUsed = memory.SwapUsed
	}
	if disks, err := platform.Disks(); err == nil {
		for _, disk := range disks {
			response.Disks = append(response.Disks, diskUsageDTO{
				Mount:  disk.Mount,
				Fstype: disk.Fstype,
				Total:  disk.Total,
				Used:   disk.Used,
				Free:   disk.Free,
			})
		}
	}

	snapshot := s.deps.Server.Snapshot(r.Context())
	metrics := s.deps.Server.Metrics(r.Context())
	response.Game.State = string(snapshot.State)
	response.Game.Healthy = snapshot.Healthy
	response.Game.PID = snapshot.PID
	response.Game.CPUPercent = metrics.CPUPercent
	response.Game.MemUsed = metrics.MemUsed
	response.Game.UptimeSeconds = snapshot.UptimeSeconds
	response.Game.InstallDir = snapshot.InstallDir

	writeJSON(w, http.StatusOK, response)
}
