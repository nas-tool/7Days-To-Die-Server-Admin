package server

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
)

// gameTimePattern 匹配 gettime 的返回，形如 "Day 3, 02:51"。
var gameTimePattern = regexp.MustCompile(`Day\s+(\d+),\s*(\d{1,2}):(\d{2})`)

const (
	bloodMoonStartHour = 22
	gameTimeCacheTTL   = 20 * time.Second
)

// GameTime 是游戏内时间与血月节奏的视图，数据来自 gettime 与 serverconfig.xml。
type GameTime struct {
	Available             bool   `json:"available"`
	Reason                string `json:"reason,omitempty"`
	Day                   int    `json:"day"`
	Hour                  int    `json:"hour"`
	Minute                int    `json:"minute"`
	Clock                 string `json:"clock"`
	BloodMoonFrequency    int    `json:"blood_moon_frequency"`
	BloodMoonRange        int    `json:"blood_moon_range"`
	BloodMoonDay          int    `json:"blood_moon_day"`
	DaysUntilBloodMoon    int    `json:"days_until_blood_moon"`
	BloodMoonToday        bool   `json:"blood_moon_today"`
	BloodMoonActive       bool   `json:"blood_moon_active"`
	BloodMoonStartHour    int    `json:"blood_moon_start_hour"`
	BloodMoonApproximate  bool   `json:"blood_moon_approximate"`
	DayNightLengthMinutes int    `json:"day_night_length_minutes"`
	RealSecondsUntilNight int64  `json:"real_seconds_until_blood_moon"`
	CachedAt              int64  `json:"cached_at"`
}

// GameTime 返回缓存的游戏内时间；缓存 20 秒，避免仪表盘轮询把 telnet 打满。
func (s *Service) GameTime(ctx context.Context) GameTime {
	s.gameTimeMu.Lock()
	cached := s.gameTime
	cachedAt := s.gameTimeAt
	s.gameTimeMu.Unlock()
	if !cachedAt.IsZero() && time.Since(cachedAt) < gameTimeCacheTTL {
		return cached
	}

	result := GameTime{
		BloodMoonFrequency:    7,
		BloodMoonStartHour:    bloodMoonStartHour,
		DayNightLengthMinutes: 60,
		CachedAt:              time.Now().UTC().Unix(),
	}
	configAvailable := false
	if document, err := servercfg.Load(s.env.Driver.Paths().ConfigFile); err == nil {
		configAvailable = true
		if value, ok := document.Get("BloodMoonFrequency"); ok {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(value)); convErr == nil && parsed > 0 {
				result.BloodMoonFrequency = parsed
			}
		}
		if value, ok := document.Get("BloodMoonRange"); ok {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(value)); convErr == nil && parsed >= 0 {
				result.BloodMoonRange = parsed
			}
		}
		if value, ok := document.Get("DayNightLength"); ok {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(value)); convErr == nil && parsed > 0 {
				result.DayNightLengthMinutes = parsed
			}
		}
	}

	status, err := s.env.Driver.Inspect(ctx)
	if err != nil || status.State != driver.StateRunning {
		result.Reason = "服务器未运行，读不到游戏内时间"
		if !configAvailable {
			result.Reason = "服务器未运行，且没有读到 serverconfig.xml"
		}
		return result
	}

	output, err := s.env.Telnet.Send(ctx, "gettime")
	if err != nil {
		result.Reason = "读取游戏内时间失败：" + err.Error()
		return result
	}
	match := gameTimePattern.FindStringSubmatch(output)
	if len(match) != 4 {
		result.Reason = "游戏返回的时间格式无法识别"
		return result
	}
	day, _ := strconv.Atoi(match[1])
	hour, _ := strconv.Atoi(match[2])
	minute, _ := strconv.Atoi(match[3])

	result.Available = true
	result.Day = day
	result.Hour = hour
	result.Minute = minute
	result.Clock = match[2] + ":" + match[3]
	result.BloodMoonDay, result.DaysUntilBloodMoon = nextBloodMoonDay(day, result.BloodMoonFrequency)
	result.BloodMoonToday = result.DaysUntilBloodMoon == 0
	result.BloodMoonActive = result.BloodMoonToday && hour >= bloodMoonStartHour
	result.BloodMoonApproximate = result.BloodMoonRange > 0
	result.RealSecondsUntilNight = realSecondsUntilBloodMoon(day, hour, minute, result)
	s.storeGameTime(result)
	return result
}

func (s *Service) storeGameTime(value GameTime) {
	s.gameTimeMu.Lock()
	s.gameTime = value
	s.gameTimeAt = time.Now()
	s.gameTimeMu.Unlock()
}

// nextBloodMoonDay 按 BloodMoonFrequency 推算下一次血月的天数与剩余天数（0 表示今天）。
func nextBloodMoonDay(day, frequency int) (int, int) {
	if frequency <= 0 {
		frequency = 7
	}
	if day <= 0 {
		return frequency, frequency
	}
	next := ((day + frequency - 1) / frequency) * frequency
	if next < frequency {
		next = frequency
	}
	return next, next - day
}

// realSecondsUntilBloodMoon 把游戏内时间换算成现实秒数：游戏 1 天 = DayNightLength 分钟。
func realSecondsUntilBloodMoon(day, hour, minute int, value GameTime) int64 {
	if value.BloodMoonFrequency <= 0 || value.BloodMoonDay <= 0 {
		return 0
	}
	now := day*24*60 + hour*60 + minute
	target := value.BloodMoonDay*24*60 + bloodMoonStartHour*60
	if target <= now {
		return 0
	}
	minutesPerDay := value.DayNightLengthMinutes
	if minutesPerDay <= 0 {
		minutesPerDay = 60
	}
	realSecondsPerGameDay := int64(minutesPerDay) * 60
	return int64(target-now) * realSecondsPerGameDay / (24 * 60)
}
