package game

import (
	"regexp"
	"strconv"
	"strings"
)

// Entity 是 `le`（list entities）输出解析出的一行实体信息。
// 游戏不同版本的字段顺序略有差异，解析器按宽容策略提取，未知字段留零值，Raw 保留原始行。
type Entity struct {
	EntityID int        `json:"entity_id"`
	Name     string     `json:"name"`
	Type     string     `json:"type"`
	Health   int        `json:"health"` // 无法解析时为 -1
	Pos      [3]float64 `json:"pos"`
	Limbo    bool       `json:"limbo"`
	Dead     bool       `json:"dead"`
	Raw      string     `json:"raw"`
}

var (
	entityIDRe     = regexp.MustCompile(`id=(-?\d+)`)
	entityNameRe   = regexp.MustCompile(`'([^']*)'`)
	entityHealthRe = regexp.MustCompile(`health=(-?\d+)`)
	entityPosRe    = regexp.MustCompile(`pos=\(\s*(-?\d+(?:\.\d+)?),\s*(-?\d+(?:\.\d+)?),\s*(-?\d+(?:\.\d+)?)\s*\)`)
	entityTotalRe  = regexp.MustCompile(`Total of (\d+) in the game`)
)

// entityTypes 按「长词优先」排列，避免 "player" 被当成别的词的子串。
var entityTypes = []string{"player", "zombie", "animal", "vehicle", "turret", "drone", "npc", "trap"}

// ParseListEntities 解析 `le` 的完整输出；total 来自 "Total of N in the game" 头，
// 若头缺失则等于解析出的条数。
func ParseListEntities(output string) ([]Entity, int) {
	var entities []Entity
	total := -1
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if m := entityTotalRe.FindStringSubmatch(line); m != nil {
			if parsed, err := strconv.Atoi(m[1]); err == nil {
				total = parsed
			}
			continue
		}
		if !strings.Contains(line, "id=") {
			continue
		}
		// 排除日志前缀行（如 "INF Executing command 'le'"）。
		if strings.Contains(line, "Executing command") || strings.Contains(line, "INF ") || strings.Contains(line, "WRN ") {
			continue
		}
		m := entityIDRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		entity := Entity{Raw: strings.TrimSpace(line), Health: -1}
		if id, err := strconv.Atoi(m[1]); err == nil {
			entity.EntityID = id
		}
		if nm := entityNameRe.FindStringSubmatch(line); nm != nil {
			entity.Name = nm[1]
		}
		if hm := entityHealthRe.FindStringSubmatch(line); hm != nil {
			if health, err := strconv.Atoi(hm[1]); err == nil {
				entity.Health = health
			}
		}
		if pm := entityPosRe.FindStringSubmatch(line); pm != nil {
			x, _ := strconv.ParseFloat(pm[1], 64)
			y, _ := strconv.ParseFloat(pm[2], 64)
			z, _ := strconv.ParseFloat(pm[3], 64)
			entity.Pos = [3]float64{x, y, z}
		}
		if strings.Contains(strings.ToLower(line), "limbo=true") {
			entity.Limbo = true
		}
		if strings.Contains(strings.ToLower(line), ", dead") {
			entity.Dead = true
		}
		entity.Type = classifyEntity(line)
		entities = append(entities, entity)
	}
	if total < 0 {
		total = len(entities)
	}
	return entities, total
}

func classifyEntity(line string) string {
	lower := strings.ToLower(line)
	// 类型词只从 pos= 之后找，避免玩家名里带 "zombie" 之类误判。
	if idx := strings.Index(lower, "pos="); idx >= 0 {
		lower = lower[idx:]
	}
	for _, kind := range entityTypes {
		if strings.Contains(lower, ", "+kind) {
			return kind
		}
	}
	return "entity"
}
