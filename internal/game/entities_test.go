package game

import "testing"

func TestParseListEntities(t *testing.T) {
	output := "2026-11-27T08:00:00 100.0 INF Executing command 'le' by Telnet from 127.0.0.1:58152\n" +
		"Total of 3 in the game\n" +
		"  1. id=171, 'Leon', limbo=False, health=100, pos=(-68.5, 65.0, 453.25), rot=(0.0, 3.4, 0.0), player\n" +
		"  2. id=172, 'zombieSteveCrawler', limbo=False, health=40, pos=(10.0, 64.0, 20.5), rot=(0.0, 0.0, 0.0), zombie, dead\n" +
		"  3. id=173, 'AnimalZombieDog', limbo=True, health=80, pos=(100.0, 70.0, -30.0), rot=(0.0, 0.0, 0.0), animal\n"

	entities, total := ParseListEntities(output)
	if total != 3 {
		t.Fatalf("total 应为 3，实际 %d", total)
	}
	if len(entities) != 3 {
		t.Fatalf("应解析出 3 个实体，实际 %d 个", len(entities))
	}

	first := entities[0]
	if first.EntityID != 171 || first.Name != "Leon" || first.Type != "player" {
		t.Fatalf("第一个实体解析错误: %+v", first)
	}
	if first.Health != 100 || first.Pos[0] != -68.5 || first.Pos[2] != 453.25 {
		t.Fatalf("第一个实体数值解析错误: %+v", first)
	}
	if first.Limbo || first.Dead {
		t.Fatalf("第一个实体不应标记 limbo/dead")
	}

	second := entities[1]
	if second.Type != "zombie" {
		t.Fatalf("名字含 zombie 前缀不影响类型判定，应为 zombie，实际 %q", second.Type)
	}
	if !second.Dead {
		t.Fatalf("第二个实体应标记 dead")
	}

	third := entities[2]
	if third.Type != "animal" {
		t.Fatalf("名字含 Animal 的实体按尾标判定应为 animal，实际 %q", third.Type)
	}
	if !third.Limbo {
		t.Fatalf("第三个实体应标记 limbo")
	}
}

func TestParseListEntities_NoEntities(t *testing.T) {
	entities, total := ParseListEntities("2026-11-27T08:27:45 1701.204 INF Executing command 'le' by Telnet\nTotal of 0 in the game\n")
	if total != 0 || len(entities) != 0 {
		t.Fatalf("空场景应返回 0 个实体，实际 total=%d len=%d", total, len(entities))
	}
}
