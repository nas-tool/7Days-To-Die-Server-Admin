package platform

import (
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

type Memory struct {
	Total     uint64
	Used      uint64
	SwapTotal uint64
	SwapUsed  uint64
}

type Disk struct {
	Total uint64
	Used  uint64
}

func MemoryInfo() (Memory, error) {
	stats, err := mem.VirtualMemory()
	if err != nil {
		return Memory{}, apperr.Wrap(apperr.CodeInternal, "读取内存信息失败", err)
	}
	return Memory{
		Total:     stats.Total,
		Used:      stats.Used,
		SwapTotal: stats.SwapTotal,
		SwapUsed:  stats.SwapTotal - stats.SwapFree,
	}, nil
}

func DiskInfo(path string) (Disk, error) {
	target := path
	if target == "" {
		workingDir, err := os.Getwd()
		if err != nil {
			return Disk{}, apperr.Wrap(apperr.CodeInternal, "获取当前目录失败", err)
		}
		target = workingDir
	}
	usage, err := disk.Usage(target)
	if err != nil {
		return Disk{}, apperr.Wrap(apperr.CodeInternal, "读取磁盘信息失败", err)
	}
	return Disk{Total: usage.Total, Used: usage.Used}, nil
}

type CPUUsage struct {
	Percent float64
	Cores   int
	Model   string
	Load1   float64
	Load5   float64
	Load15  float64
}

type Host struct {
	Hostname        string
	Platform        string
	PlatformVersion string
	Kernel          string
	Arch            string
	Uptime          uint64
	BootTime        uint64
}

type DiskUsage struct {
	Mount  string
	Fstype string
	Total  uint64
	Used   uint64
	Free   uint64
}

var cpuCache struct {
	mu    sync.Mutex
	value float64
	at    time.Time
}

func CPUUsageInfo() (CPUUsage, error) {
	usage := CPUUsage{}
	percent, err := hostCPUPercent()
	if err != nil {
		return usage, err
	}
	usage.Percent = percent
	if info, err := cpu.Info(); err == nil && len(info) > 0 {
		usage.Model = strings.TrimSpace(info[0].ModelName)
	}
	if cores, err := cpu.Counts(true); err == nil {
		usage.Cores = cores
	}
	if avg, err := load.Avg(); err == nil {
		usage.Load1 = avg.Load1
		usage.Load5 = avg.Load5
		usage.Load15 = avg.Load15
	}
	return usage, nil
}

func hostCPUPercent() (float64, error) {
	cpuCache.mu.Lock()
	defer cpuCache.mu.Unlock()
	if time.Since(cpuCache.at) < time.Second {
		return cpuCache.value, nil
	}
	values, err := cpu.Percent(0, false)
	if err != nil {
		return cpuCache.value, apperr.Wrap(apperr.CodeInternal, "读取 CPU 使用率失败", err)
	}
	if len(values) == 0 {
		return cpuCache.value, nil
	}
	cpuCache.value = values[0]
	cpuCache.at = time.Now()
	return cpuCache.value, nil
}

func HostInfo() (Host, error) {
	info, err := host.Info()
	if err != nil {
		return Host{}, apperr.Wrap(apperr.CodeInternal, "读取主机信息失败", err)
	}
	return Host{
		Hostname:        info.Hostname,
		Platform:        info.Platform,
		PlatformVersion: info.PlatformVersion,
		Kernel:          info.KernelVersion,
		Arch:            info.KernelArch,
		Uptime:          info.Uptime,
		BootTime:        info.BootTime,
	}, nil
}

var virtualFilesystems = map[string]struct{}{
	"autofs": {}, "binfmt_misc": {}, "bpf": {}, "cgroup": {}, "cgroup2": {},
	"configfs": {}, "debugfs": {}, "devpts": {}, "devtmpfs": {}, "fusectl": {},
	"hugetlbfs": {}, "mqueue": {}, "nsfs": {}, "overlay": {}, "proc": {},
	"pstore": {}, "ramfs": {}, "rpc_pipefs": {}, "securityfs": {}, "squashfs": {},
	"sysfs": {}, "tmpfs": {}, "tracefs": {},
}

func Disks() ([]DiskUsage, error) {
	partitions, err := disk.Partitions(false)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "读取磁盘分区失败", err)
	}
	result := make([]DiskUsage, 0, len(partitions))
	seen := make(map[string]struct{}, len(partitions))
	for _, partition := range partitions {
		if _, virtual := virtualFilesystems[strings.ToLower(partition.Fstype)]; virtual {
			continue
		}
		if _, duplicate := seen[partition.Mountpoint]; duplicate {
			continue
		}
		usage, err := disk.Usage(partition.Mountpoint)
		if err != nil || usage.Total < 256<<20 {
			continue
		}
		seen[partition.Mountpoint] = struct{}{}
		result = append(result, DiskUsage{
			Mount:  partition.Mountpoint,
			Fstype: partition.Fstype,
			Total:  usage.Total,
			Used:   usage.Used,
			Free:   usage.Free,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Mount < result[j].Mount })
	return result, nil
}
