package gamecatalog

import (
	"strings"
	"testing"
)

func TestParseItems_ReadsItemNames(t *testing.T) {
	xml := `<?xml version="1.0"?>
<items>
	<item name="ammo9mmBulletBall"><property name="Stacknumber" value="150"/></item>
	<item name="ammo9mmBulletAP"/>
	<item name="ammo9mmBulletBall"/>
</items>`
	names, err := ParseItems(strings.NewReader(xml))
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if len(names) != 2 || names[0] != "ammo9mmBulletAP" || names[1] != "ammo9mmBulletBall" {
		t.Fatalf("物品名解析结果 = %v", names)
	}
}

func TestParseLocalization_PrefersChineseThenEnglish(t *testing.T) {
	csv := "Key,File,Type,english,schinese\n" +
		"ammo9mmBulletBall,items,Ammo,9mm Ammo,9毫米弹药\n" +
		"ammo9mmBulletAP,items,Ammo,AP 9mm Ammo,\n" +
		"unrelated,items,Ammo,Other,其他\n"
	keys := map[string]struct{}{"ammo9mmBulletBall": {}, "ammo9mmBulletAP": {}}
	labels, err := ParseLocalization(strings.NewReader(csv), keys)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if labels["ammo9mmBulletBall"] != "9毫米弹药" {
		t.Errorf("简体中文应优先，实际 %q", labels["ammo9mmBulletBall"])
	}
	if labels["ammo9mmBulletAP"] != "AP 9mm Ammo" {
		t.Errorf("中文缺失时应回退英文，实际 %q", labels["ammo9mmBulletAP"])
	}
	if _, ok := labels["unrelated"]; ok {
		t.Error("不应包含未请求的键")
	}
}

func TestParseHelp_ExtractsCommandsAndAliases(t *testing.T) {
	output := `*** Generic Console Help ***
To get further help on a specific topic or command type (without the brackets)
    help <topic / command>
*** List of Commands ***
 admin => Manage user permission levels
 give  => give an item to a player (entity id or name)
 teleportplayer tele => Teleport a given player
 Dynamic mesh zz => Dynamic mesh
* => Search for all commands matching a string
`
	commands := ParseHelp(output)
	if len(commands) != 3 {
		t.Fatalf("应解析出 3 条指令，实际 %d：%+v", len(commands), commands)
	}
	byName := make(map[string]Command, len(commands))
	for _, command := range commands {
		byName[command.Name] = command
	}
	if got := byName["teleportplayer"]; len(got.Aliases) != 1 || got.Aliases[0] != "tele" {
		t.Errorf("teleportplayer 别名 = %v", got.Aliases)
	}
	if byName["give"].Description != "give an item to a player (entity id or name)" {
		t.Errorf("give 说明 = %q", byName["give"].Description)
	}
	if _, ok := byName["*"]; ok {
		t.Error("通配符行不应被当作指令")
	}
}
