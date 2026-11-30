package server

import (
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

func allowedForRole(role, command string) bool {
	return game.Allowed(role, command)
}

func storeMetrics(metrics driver.Metrics) store.MetricSample {
	return store.MetricSample{
		TS:         time.Now().UTC(),
		CPUPercent: metrics.CPUPercent,
		MemUsed:    metrics.MemUsed,
		MemTotal:   metrics.MemTotal,
		SwapUsed:   metrics.SwapUsed,
		SwapTotal:  metrics.SwapTotal,
		DiskUsed:   metrics.DiskUsed,
		DiskTotal:  metrics.DiskTotal,
		HostCPU:    metrics.HostCPU,
		HostMem:    metrics.HostMem,
	}
}
