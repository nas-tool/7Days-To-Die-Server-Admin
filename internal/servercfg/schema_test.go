package servercfg

import "testing"

func TestRender_WhenBoolFieldHoldsNumber_ExpectInvalidReason(t *testing.T) {
	document, err := Parse([]byte(`<ServerSettings>
	<property name="EACEnabled" value="2"/>
	<property name="ServerMaxPlayerCount" value="8"/>
</ServerSettings>
`))
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	groups, _ := schema.Render(document)
	reasons := map[string]string{}
	for _, group := range groups {
		for _, field := range group.Fields {
			reasons[field.Key] = field.InvalidReason
		}
	}
	if reasons["EACEnabled"] == "" {
		t.Fatal("布尔字段写成数字时应标出非法原因，否则用户改完配置重启就失败")
	}
	if reasons["ServerMaxPlayerCount"] != "" {
		t.Fatalf("合法值不应被标记，实际 %q", reasons["ServerMaxPlayerCount"])
	}
}

func TestValidate_WhenWorldGenSizeNotMultiple_ExpectError(t *testing.T) {
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	if err := schema.Validate(map[string]string{"WorldGenSize": "6145"}); err == nil {
		t.Fatal("官方要求随机地图尺寸必须是 2048 的倍数，6145 应被拒绝")
	}
	if err := schema.Validate(map[string]string{"WorldGenSize": "8192"}); err != nil {
		t.Fatalf("合法尺寸不应报错: %v", err)
	}
}

func TestRender_WhenEnumOutOfRange_ExpectInvalidReason(t *testing.T) {
	document, err := Parse([]byte(`<ServerSettings>
	<property name="PlayerKillingMode" value="9"/>
</ServerSettings>
`))
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	groups, _ := schema.Render(document)
	for _, group := range groups {
		for _, field := range group.Fields {
			if field.Key == "PlayerKillingMode" {
				if field.InvalidReason == "" {
					t.Fatal("越界的枚举值应标出非法原因")
				}
				return
			}
		}
	}
	t.Fatal("未渲染出 PlayerKillingMode 字段")
}

// V3.x 已把玩法项合并进 SandboxCode，这些键不再出现在 serverconfig.xml 里。
func TestSchema_DoesNotContainPreV3GameplayKeys(t *testing.T) {
	removed := []string{
		"GameDifficulty", "XPMultiplier", "LootAbundance", "LootRespawnDays", "BloodMoonFrequency",
		"BloodMoonEnemyCount", "DropOnDeath", "EnemySpawnMode", "AirDropFrequency", "AirDropMarker",
		"BlockDurabilityModifier", "ZombieFeralSense",
	}
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	for _, key := range removed {
		if _, exists := schema.Field(key); exists {
			t.Fatalf("%s 在 V3.x 已移出 serverconfig.xml，schema 不应再收录（会静默无效）", key)
		}
	}
}

func TestSchema_HasSandboxEditorField(t *testing.T) {
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	field, exists := schema.Field(SandboxKey)
	if !exists {
		t.Fatal("schema 必须收录 SandboxCode，否则它会被当成未收录项且无法通过校验")
	}
	if field.Type != "sandbox" {
		t.Fatalf("SandboxCode 的类型应为 sandbox，实际 %q", field.Type)
	}
}
