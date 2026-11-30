package game

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ChatMessage 是日志里解析出来的一条聊天记录。
type ChatMessage struct {
	Seq      int64  `json:"seq"`
	TS       int64  `json:"ts"`
	Name     string `json:"name"`
	EntityID int    `json:"entity_id"`
	Target   string `json:"target"`
	Message  string `json:"message"`
	System   bool   `json:"system"`
}

var (
	chatPatternFrom   = regexp.MustCompile(`Chat \(from (?:'|")([^'"]*)(?:'|"), entity id (?:'|")(-?\d*)(?:'|"), to (?:'|")([^'"]*)(?:'|")\): (.*)$`)
	chatPatternPlayer = regexp.MustCompile(`Chat \(player\) ([^:]+): (.*)$`)
	logTimestamp      = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})`)
)

// LineTimestamp 解析日志行首的时间戳，按服务器本地时区解释。
func LineTimestamp(line string) (time.Time, bool) {
	match := logTimestamp.FindStringSubmatch(strings.TrimSpace(line))
	if len(match) != 2 {
		return time.Time{}, false
	}
	parsed, err := time.ParseInLocation("2006-01-02T15:04:05", match[1], time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// ParseChat 从一行日志中解析聊天内容，兼容 V2 的 from/entity id 格式与旧版 player 格式。
func ParseChat(line string) (ChatMessage, bool) {
	if !strings.Contains(line, "Chat (") {
		return ChatMessage{}, false
	}
	if match := chatPatternFrom.FindStringSubmatch(line); len(match) == 5 {
		entityID, _ := strconv.Atoi(strings.TrimSpace(match[2]))
		name := strings.TrimSpace(match[1])
		return ChatMessage{
			Name:     name,
			EntityID: entityID,
			Target:   strings.TrimSpace(match[3]),
			Message:  strings.TrimSpace(match[4]),
			System:   name == "-non-player-" || name == "Server" || entityID <= 0,
		}, true
	}
	if match := chatPatternPlayer.FindStringSubmatch(line); len(match) == 3 {
		name := strings.TrimSpace(match[1])
		return ChatMessage{
			Name:    name,
			Target:  "Global",
			Message: strings.TrimSpace(match[2]),
			System:  name == "-non-player-" || name == "Server",
		}, true
	}
	return ChatMessage{}, false
}
