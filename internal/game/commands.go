package game

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	RoleSuper = "super"
	RoleOps   = "ops"
	RoleGame  = "game"
)

var baseCommands = map[string]struct{}{
	"saveworld": {},
	"shutdown":  {},
	"say":       {},
	"kick":      {},
	"ban":       {},
	"admin":     {},
	"whitelist": {},
	"version":   {},
	"lp":        {},
	"mem":       {},
	"gettime":   {},
	"weather":   {},
}

var gameRoleCommands = map[string]struct{}{
	"say":       {},
	"lp":        {},
	"version":   {},
	"gettime":   {},
	"saveworld": {},
}

var (
	// 玩家行形如 `0. id=171, Leon, pos=...`；`Total of N in the game` 是尾行。
	playerRowPattern   = regexp.MustCompile(`^\s*\d+\.\s+`)
	playerTotalPattern = regexp.MustCompile(`(?i)total of (\d+)\s+in the game`)
	playerNamePattern  = regexp.MustCompile(`^\s*\d+\.\s+id=\d+\s*,\s*([^,]+?)\s*,`)
	// 极旧版本（Alpha 时代）没有 id/steamid 键，行首直接是 17 位 SteamID。
	legacyPlayerPattern = regexp.MustCompile(`^\s*\d+\.\s+(\d{17})\s*,\s*([^,]+)`)
)

// Player 对应 telnet `lp` 输出的一行。
type Player struct {
	EntityID    int
	SteamID     string
	CrossID     string
	Name        string
	Position    string
	Ping        int
	Level       int
	Health      int
	Deaths      int
	Zombies     int
	PlayerKills int
	Score       int
	IP          string
}

func CommandName(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

// Allowed 判断角色能否执行该指令。超管可执行游戏提供的全部指令，运维与游戏角色受白名单限制。
func Allowed(role, line string) bool {
	name := CommandName(line)
	if name == "" {
		return false
	}
	if role == RoleSuper {
		return true
	}
	if _, ok := baseCommands[name]; !ok {
		return false
	}
	switch role {
	case RoleOps:
		return true
	case RoleGame:
		_, ok := gameRoleCommands[name]
		return ok
	default:
		return false
	}
}

// AllowedCommands 返回某个角色可以执行的指令名，用于在拒绝时直接告诉用户能用什么。
func AllowedCommands(role string) []string {
	set := baseCommands
	if role == RoleGame {
		set = gameRoleCommands
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func Broadcast(message string) string {
	return "say " + quote(message)
}

// PlatformUserID 把裸 SteamID 转成指令要求的 `Steam_<17位>`；EOS 账号原样返回。
func PlatformUserID(steamID string) string {
	trimmed := strings.TrimSpace(steamID)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "_") {
		return trimmed
	}
	return "Steam_" + trimmed
}

func Kick(steamID, reason string) string {
	user := PlatformUserID(steamID)
	if reason == "" {
		return fmt.Sprintf("kick %s", user)
	}
	return fmt.Sprintf("kick %s %s", user, quote(reason))
}

// Ban 生成封禁指令；V3.x 的时长只接受「整数 + 单位」，永久封禁写作 100 years。
func Ban(steamID, reason string, durationHours int) string {
	user := PlatformUserID(steamID)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "违反服务器规则"
	}
	if durationHours <= 0 {
		return fmt.Sprintf("ban add %s 100 years %s", user, quote(reason))
	}
	return fmt.Sprintf("ban add %s %d hours %s", user, durationHours, quote(reason))
}

func Unban(steamID string) string {
	return fmt.Sprintf("ban remove %s", PlatformUserID(steamID))
}

// SetAdmin 设置游戏内权限等级：0 最高，1000 等于未授权，负数表示移除。
func SetAdmin(steamID string, level int) string {
	user := PlatformUserID(steamID)
	if level < 0 {
		return fmt.Sprintf("admin remove %s", user)
	}
	return fmt.Sprintf("admin add %s %d", user, level)
}

func SetWhitelist(steamID string, enabled bool) string {
	user := PlatformUserID(steamID)
	if enabled {
		return fmt.Sprintf("whitelist add %s", user)
	}
	return fmt.Sprintf("whitelist remove %s", user)
}

// GiveItem 生成对目标玩家发放物品的指令；quality 为 0 时省略品质参数。
func GiveItem(target, item string, amount, quality int) string {
	if quality > 0 {
		return fmt.Sprintf("give %s %s %d %d", target, item, amount, quality)
	}
	return fmt.Sprintf("give %s %s %d", target, item, amount)
}

// TeleportPlayer 生成把目标玩家传送到坐标的指令；y 传 -1 表示落地。
// V2（3.4 起）的 teleportplayer 只接受整数方块坐标，小数会被游戏拒绝
// （"x argument is not a valid integer"），因此这里统一四舍五入到方块。
func TeleportPlayer(target string, x, y, z float64) string {
	return fmt.Sprintf("teleportplayer %s %d %d %d", target, blockCoord(x), blockCoord(y), blockCoord(z))
}

// blockCoord 把世界坐标换算成方块整数。
func blockCoord(value float64) int64 {
	return int64(math.Round(value))
}

// TeleportPlayerTo 生成把目标玩家传送到另一名在线玩家身边的指令。
func TeleportPlayerTo(target, destination string) string {
	return fmt.Sprintf("teleportplayer %s %s", target, destination)
}

func KillPlayer(target string) string {
	return fmt.Sprintf("kill %s", target)
}

func GiveXP(target string, amount int) string {
	return fmt.Sprintf("givexp %s %d", target, amount)
}

func ApplyBuff(target, buff string) string {
	return fmt.Sprintf("buffplayer %s %s", target, buff)
}

func RemoveBuff(target, buff string) string {
	return fmt.Sprintf("debuffplayer %s %s", target, buff)
}

// PrivateMessage 生成私聊指令，消息带引号以保留空格。
func PrivateMessage(target, message string) string {
	return fmt.Sprintf("pm %s %s", target, quote(message))
}

// CommandFailure 从 telnet 回显里识别游戏的拒绝信息，返回第一行匹配内容，未被拒绝时返回空串。
func CommandFailure(output string) string {
	markers := []string{
		"is not a valid entity id",
		"item not found",
		"player not found",
		"is not a valid integer",
		"unknown command",
		"no such command",
		"is not a valid",
		"denied command",
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		for _, marker := range markers {
			if strings.Contains(lower, marker) {
				return line
			}
		}
	}
	return ""
}

// PlayerTotal 读取 `lp` 尾行 `Total of N in the game` 的 N。
func PlayerTotal(output string) (int, bool) {
	match := playerTotalPattern.FindStringSubmatch(output)
	if len(match) != 2 {
		return 0, false
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, false
	}
	return value, true
}

// ParsePlayers 解析 `lp` 指令输出。第二个返回值表示输出是否被正确识别。
func ParsePlayers(output string) ([]Player, bool) {
	players := make([]Player, 0, 8)
	seen := make(map[string]struct{}, 8)
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if !playerRowPattern.MatchString(line) {
			continue
		}
		player, ok := parsePlayerLine(line)
		if !ok {
			continue
		}
		key := player.SteamID
		if key == "" {
			key = player.CrossID
		}
		if key == "" {
			key = player.Name
		}
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		players = append(players, player)
	}
	if len(players) == 0 {
		total, ok := PlayerTotal(output)
		return players, ok && total == 0
	}
	return players, true
}

func parsePlayerLine(line string) (Player, bool) {
	player := Player{
		EntityID:    fieldInt(line, "id"),
		CrossID:     fieldValue(line, "crossid"),
		Position:    fieldParen(line, "pos"),
		Ping:        fieldInt(line, "ping"),
		Level:       fieldInt(line, "level"),
		Health:      fieldInt(line, "health"),
		Deaths:      fieldInt(line, "deaths"),
		Zombies:     fieldInt(line, "zombies"),
		PlayerKills: fieldInt(line, "players"),
		Score:       fieldInt(line, "score"),
		IP:          fieldValue(line, "ip"),
	}
	// V2.0+：pltfmid=Steam_76561199038029163；旧版：steamid=76561199038029163
	player.SteamID = steamIDFromPlatform(fieldValue(line, "pltfmid"))
	if player.SteamID == "" {
		player.SteamID = normalizeSteamID(fieldValue(line, "steamid"))
	}
	if match := playerNamePattern.FindStringSubmatch(line); len(match) == 2 {
		player.Name = strings.TrimSpace(match[1])
	}
	if player.Name == "" && player.SteamID == "" {
		if match := legacyPlayerPattern.FindStringSubmatch(line); len(match) == 3 {
			player.SteamID = match[1]
			player.Name = strings.TrimSpace(match[2])
		}
	}
	if player.Name == "" && player.SteamID == "" && player.CrossID == "" {
		return Player{}, false
	}
	return player, true
}

// steamIDFromPlatform 从 `pltfmid` 取值（如 Steam_76561199038029163）中提取 17 位 SteamID。
func steamIDFromPlatform(value string) string {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"steam_", "steam"} {
		if strings.HasPrefix(lower, prefix) {
			return normalizeSteamID(trimmed[len(prefix):])
		}
	}
	return ""
}

func normalizeSteamID(value string) string {
	candidate := strings.TrimSpace(value)
	if len(candidate) == 17 && isDigits(candidate) {
		return candidate
	}
	return ""
}

// fieldValue 取 `key=value` 形式的字段值，value 以逗号、空格或右括号结束。
// 通过校验前一个字符避免 `id` 误命中 `pltfmid`、`crossid`。
func fieldValue(line, key string) string {
	needle := key + "="
	offset := 0
	for {
		index := strings.Index(line[offset:], needle)
		if index < 0 {
			return ""
		}
		start := offset + index
		if start == 0 || isFieldSeparator(line[start-1]) {
			rest := line[start+len(needle):]
			if cut := strings.IndexAny(rest, ", )"); cut >= 0 {
				rest = rest[:cut]
			}
			return strings.TrimSpace(rest)
		}
		offset = start + len(needle)
	}
}

func fieldInt(line, key string) int {
	value := fieldValue(line, key)
	if value == "" {
		return 0
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return number
}

// fieldParen 取 `key=(a, b, c)` 形式的字段，值内部本身含逗号，不能用 fieldValue。
func fieldParen(line, key string) string {
	needle := key + "=("
	index := strings.Index(line, needle)
	if index < 0 {
		return ""
	}
	rest := line[index+len(needle):]
	if end := strings.IndexByte(rest, ')'); end >= 0 {
		return strings.TrimSpace(rest[:end])
	}
	return ""
}

func isFieldSeparator(char byte) bool {
	switch char {
	case ' ', ',', '(', '\t':
		return true
	default:
		return false
	}
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	_, err := strconv.Atoi(value)
	return err == nil
}

func quote(value string) string {
	cleaned := strings.ReplaceAll(value, `"`, `'`)
	cleaned = strings.ReplaceAll(cleaned, "\r", " ")
	cleaned = strings.ReplaceAll(cleaned, "\n", " ")
	return `"` + cleaned + `"`
}

// BanEntry 是 `ban list` 回显里的一条封禁记录。
type BanEntry struct {
	UserID string
	Name   string
	Reason string
}

// 形如：`  2126-11-27 03:35:39 - EOS_000272c0... (Leon) - 永久测试`
var banEntryPattern = regexp.MustCompile(`^\s*\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\s+-\s+(\S+)\s+\((.*?)\)\s+-\s+(.*)$`)

// ParseBanEntries 解析 `ban list` 输出（表头行不匹配，会被跳过）。
func ParseBanEntries(output string) []BanEntry {
	entries := make([]BanEntry, 0, 4)
	for _, rawLine := range strings.Split(output, "\n") {
		match := banEntryPattern.FindStringSubmatch(strings.TrimRight(rawLine, "\r"))
		if len(match) != 4 {
			continue
		}
		entries = append(entries, BanEntry{
			UserID: match[1],
			Name:   strings.TrimSpace(match[2]),
			Reason: strings.TrimSpace(match[3]),
		})
	}
	return entries
}

// FindBanUserID 在封禁列表里定位某个玩家的实际条目 ID（先按 UserID，再按玩家名）。
func FindBanUserID(entries []BanEntry, steamID, name string) string {
	want := PlatformUserID(steamID)
	for _, entry := range entries {
		if strings.EqualFold(entry.UserID, want) {
			return entry.UserID
		}
	}
	if name == "" {
		return ""
	}
	for _, entry := range entries {
		if strings.EqualFold(strings.TrimSpace(entry.Name), strings.TrimSpace(name)) {
			return entry.UserID
		}
	}
	return ""
}
