package game

import "testing"

// 以下样本取自 V 3.4.0 (b10) 专用服务端 telnet `lp` 的真实回显。
const lpV340Single = "2026-11-27T03:19:28 3279.380 INF Executing command 'lp' by Telnet from 127.0.0.1:37080\r\n" +
	"0. id=171, Leon, pos=(-272.3, 61.1, 453.0), rot=(-8.4, 8.4, 0.0), remote=True, health=100, " +
	"deaths=0, zombies=0, players=0, score=0, level=1, pltfmid=Steam_76561199038029163, " +
	"crossid=EOS_000272c0203f485781a997cc91ed1f2b, ip=10.0.0.254, ping=11\r\n" +
	"Total of 1 in the game\r\n"

const lpV340Multiple = "0. id=171, Leon, pos=(-272.3, 61.1, 453.0), rot=(-8.4, 8.4, 0.0), remote=True, health=100, " +
	"deaths=2, zombies=7, players=1, score=30, level=4, pltfmid=Steam_76561199038029163, " +
	"crossid=EOS_000272c0203f485781a997cc91ed1f2b, ip=10.0.0.254, ping=11\r\n" +
	"1. id=172, Zhang San, pos=(10.5, 60.0, -3.25), rot=(0.0, 90.0, 0.0), remote=True, health=85, " +
	"deaths=0, zombies=3, players=0, score=5, level=2, pltfmid=Steam_76561198000000001, " +
	"crossid=EOS_000272c0203f485781a997cc91ed1f2c, ip=10.0.0.77, ping=42\r\n" +
	"Total of 2 in the game\r\n"

// A20 及更早版本使用 steamid= 键。
const lpLegacy = "0. id=42, OldSchool, steamid=76561198000000002, online=True, ip=1.2.3.4, ping=30\r\n" +
	"Total of 1 in the game\r\n"

// 跨平台玩家（主机 / Epic）没有 SteamID，只有 EOS 账号。
const lpCrossplayOnly = "0. id=200, ConsoleGuy, pos=(1.0, 2.0, 3.0), rot=(0.0, 0.0, 0.0), " +
	"health=100, level=7, pltfmid=EOS_0002abcdefabcdefabcdefabcdefab, " +
	"crossid=EOS_0002abcdefabcdefabcdefabcdefab, ip=10.0.0.9, ping=88\r\n" +
	"Total of 1 in the game\r\n"

func TestParsePlayers_V340_RealOutput(t *testing.T) {
	players, parsed := ParsePlayers(lpV340Single)
	if !parsed {
		t.Fatal("V3.4.0 输出应被识别为解析成功")
	}
	if len(players) != 1 {
		t.Fatalf("玩家数 = %d，期望 1", len(players))
	}
	got := players[0]
	if got.SteamID != "76561199038029163" {
		t.Errorf("SteamID = %q，期望 76561199038029163（应从 pltfmid 提取）", got.SteamID)
	}
	if got.Name != "Leon" {
		t.Errorf("Name = %q，期望 Leon", got.Name)
	}
	if got.CrossID != "EOS_000272c0203f485781a997cc91ed1f2b" {
		t.Errorf("CrossID = %q", got.CrossID)
	}
	if got.EntityID != 171 || got.Level != 1 || got.Ping != 11 || got.Health != 100 {
		t.Errorf("数值字段解析错误：%+v", got)
	}
	if got.Position != "-272.3, 61.1, 453.0" {
		t.Errorf("Position = %q，期望 -272.3, 61.1, 453.0", got.Position)
	}
}

func TestParsePlayers_V340_Multiple(t *testing.T) {
	players, parsed := ParsePlayers(lpV340Multiple)
	if !parsed {
		t.Fatal("应解析成功")
	}
	if len(players) != 2 {
		t.Fatalf("玩家数 = %d，期望 2", len(players))
	}
	if players[0].SteamID != "76561199038029163" || players[1].SteamID != "76561198000000001" {
		t.Errorf("SteamID 解析错误：%q, %q", players[0].SteamID, players[1].SteamID)
	}
	if players[1].Name != "Zhang San" {
		t.Errorf("Name = %q，期望 Zhang San", players[1].Name)
	}
	if players[0].Deaths != 2 || players[0].Zombies != 7 || players[0].PlayerKills != 1 || players[0].Score != 30 || players[0].Level != 4 {
		t.Errorf("统计字段解析错误：%+v", players[0])
	}
	if players[1].Position != "10.5, 60.0, -3.25" {
		t.Errorf("Position = %q", players[1].Position)
	}
}

func TestParsePlayers_LegacySteamIDKey(t *testing.T) {
	players, parsed := ParsePlayers(lpLegacy)
	if !parsed || len(players) != 1 {
		t.Fatalf("旧格式解析失败：parsed=%v len=%d", parsed, len(players))
	}
	if players[0].SteamID != "76561198000000002" || players[0].Name != "OldSchool" {
		t.Errorf("旧格式解析错误：%+v", players[0])
	}
}

func TestParsePlayers_CrossplayOnly(t *testing.T) {
	players, parsed := ParsePlayers(lpCrossplayOnly)
	if !parsed || len(players) != 1 {
		t.Fatalf("跨平台玩家解析失败：parsed=%v", parsed)
	}
	if players[0].SteamID != "" {
		t.Errorf("跨平台玩家不应有 SteamID，实际 %q", players[0].SteamID)
	}
	if players[0].CrossID == "" || players[0].Name != "ConsoleGuy" {
		t.Errorf("跨平台玩家字段错误：%+v", players[0])
	}
}

func TestParsePlayers_EmptyServer(t *testing.T) {
	players, parsed := ParsePlayers("0 players connected.\r\nTotal of 0 in the game\r\n")
	if !parsed {
		t.Fatal("无人时应判定为解析成功")
	}
	if len(players) != 0 {
		t.Fatalf("玩家数 = %d，期望 0", len(players))
	}
}

func TestParsePlayers_TotalMismatchIsNotSilent(t *testing.T) {
	players, parsed := ParsePlayers("some completely different output\r\nTotal of 1 in the game\r\n")
	if parsed {
		t.Fatal("无法识别玩家行时应返回 parsed=false")
	}
	if len(players) != 0 {
		t.Fatalf("玩家数 = %d，期望 0", len(players))
	}
}

func TestParsePlayers_Garbage(t *testing.T) {
	if _, parsed := ParsePlayers("*** Connected with 7DTD server.\r\n"); parsed {
		t.Fatal("无关输出不应判定为解析成功")
	}
}

func TestParsePlayers_DeduplicatesBySteamID(t *testing.T) {
	players, _ := ParsePlayers(lpV340Single + lpV340Single)
	if len(players) != 1 {
		t.Fatalf("重复行应去重，实际 %d 条", len(players))
	}
}

func TestFieldValue_DoesNotMatchSuffixKeys(t *testing.T) {
	line := "0. id=171, Leon, pltfmid=Steam_76561199038029163, crossid=EOS_abc, ping=11"
	if got := fieldValue(line, "id"); got != "171" {
		t.Errorf("id = %q，不应命中 pltfmid/crossid", got)
	}
	if got := fieldValue(line, "ip"); got != "" {
		t.Errorf("ip = %q，不应命中 ping", got)
	}
	if got := fieldValue(line, "crossid"); got != "EOS_abc" {
		t.Errorf("crossid = %q", got)
	}
}

// 以下回显取自 V 3.4.0 (b10) 对 telnet 指令的真实应答。
const (
	replyInvalidUser = "\"76561199038029163\" is not a valid entity id, player name or user id.\r\n"
	replyInvalidUnit = "\"permanent\" is not a valid integer.\r\n"
	replyAdminOK     = "Steam_76561199038029163 added with permission level of 0.\r\n"
	replyBanOK       = "Steam_76561199038029163 banned until 2026-11-27 04:32:38, reason: 测试封禁.\r\n"
	replyWhitelistOK = "Steam_76561199038029163 added to whitelist.\r\nWhitelist only mode has been ACTIVATED!\r\n"
	replyUnknownCmdA = "Unknown command\r\n"
)

func TestPlatformUserID(t *testing.T) {
	cases := map[string]string{
		"76561199038029163":                    "Steam_76561199038029163",
		"  76561199038029163  ":                "Steam_76561199038029163",
		"Steam_76561199038029163":              "Steam_76561199038029163",
		"EOS_000272c0203f485781a997cc91ed1f2b": "EOS_000272c0203f485781a997cc91ed1f2b",
		"":                                     "",
	}
	for input, want := range cases {
		if got := PlatformUserID(input); got != want {
			t.Errorf("PlatformUserID(%q) = %q，期望 %q", input, got, want)
		}
	}
}

func TestKick_UsesPlatformPrefix(t *testing.T) {
	if got := Kick("76561199038029163", "外挂"); got != `kick Steam_76561199038029163 "外挂"` {
		t.Errorf("Kick = %q", got)
	}
	if got := Kick("76561199038029163", ""); got != "kick Steam_76561199038029163" {
		t.Errorf("无理由 Kick = %q", got)
	}
}

func TestBan_PermanentUsesYears(t *testing.T) {
	got := Ban("76561199038029163", "扰乱秩序", 0)
	want := `ban add Steam_76561199038029163 100 years "扰乱秩序"`
	if got != want {
		t.Errorf("永久封禁 = %q，期望 %q", got, want)
	}
	if got := Ban("76561199038029163", "24小时", 24); got != `ban add Steam_76561199038029163 24 hours "24小时"` {
		t.Errorf("限时封禁 = %q", got)
	}
}

func TestSetAdmin_LevelSemantics(t *testing.T) {
	if got := SetAdmin("76561199038029163", 0); got != "admin add Steam_76561199038029163 0" {
		t.Errorf("授予最高权限 = %q", got)
	}
	if got := SetAdmin("76561199038029163", -1); got != "admin remove Steam_76561199038029163" {
		t.Errorf("移除管理员 = %q", got)
	}
}

func TestSetWhitelist_UsesPlatformPrefix(t *testing.T) {
	if got := SetWhitelist("76561199038029163", true); got != "whitelist add Steam_76561199038029163" {
		t.Errorf("加入白名单 = %q", got)
	}
	if got := Unban("76561199038029163"); got != "ban remove Steam_76561199038029163" {
		t.Errorf("解除封禁 = %q", got)
	}
}

func TestCommandFailure_DetectsRejection(t *testing.T) {
	rejected := map[string]string{
		"裸 SteamID": replyInvalidUser,
		"非法时长单位":    replyInvalidUnit,
		"未知指令":      replyUnknownCmdA,
		"物品不存在":     "Item not found.\r\n",
		"混在日志里的拒绝":  "2026-11-27T03:32:14 4045.773 INF Executing command 'admin add 171 0' by Telnet\r\n" + replyInvalidUser,
	}
	for name, output := range rejected {
		if got := CommandFailure(output); got == "" {
			t.Errorf("%s：应识别为拒绝，实际未识别", name)
		}
	}
	accepted := []string{replyAdminOK, replyBanOK, replyWhitelistOK, "", "Day 1, 11:12\r\n"}
	for _, output := range accepted {
		if got := CommandFailure(output); got != "" {
			t.Errorf("正常回显被误判为拒绝：%q → %q", output, got)
		}
	}
}

func TestAllowedCommands(t *testing.T) {
	super := AllowedCommands(RoleSuper)
	if len(super) == 0 {
		t.Fatal("super 可用指令不应为空")
	}
	game := AllowedCommands(RoleGame)
	for _, name := range game {
		found := false
		for _, allowed := range super {
			if allowed == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("game 角色指令 %q 不在 super 集合中", name)
		}
	}
}

const banListSample = "Executing command 'ban list' by Telnet from 127.0.0.1:48508\r\n" +
	"Ban list entries:\r\n" +
	"  Banned until - UserID (name) - Reason\r\n" +
	"  2126-11-27 03:35:39 - EOS_000272c0203f485781a997cc91ed1f2b (Leon) - 永久测试\r\n" +
	"  2026-11-27 04:32:38 - Steam_76561198000000001 (Other) - 刷物品\r\n"

func TestParseBanEntries(t *testing.T) {
	entries := ParseBanEntries(banListSample)
	if len(entries) != 2 {
		t.Fatalf("解析到 %d 条，期望 2", len(entries))
	}
	if entries[0].UserID != "EOS_000272c0203f485781a997cc91ed1f2b" || entries[0].Name != "Leon" {
		t.Errorf("第一条解析错误：%+v", entries[0])
	}
	if entries[1].Reason != "刷物品" {
		t.Errorf("原因解析错误：%q", entries[1].Reason)
	}
}

func TestFindBanUserID(t *testing.T) {
	entries := ParseBanEntries(banListSample)
	if got := FindBanUserID(entries, "76561198000000001", "Other"); got != "Steam_76561198000000001" {
		t.Errorf("Steam_ 命中失败：%q", got)
	}
	if got := FindBanUserID(entries, "76561199038029163", "Leon"); got != "EOS_000272c0203f485781a997cc91ed1f2b" {
		t.Errorf("按名字兜底失败：%q", got)
	}
	if got := FindBanUserID(entries, "76561199000000000", "Nobody"); got != "" {
		t.Errorf("不应匹配到任何条目，实际 %q", got)
	}
}

func TestAdminLevelSemanticsMatchGameHelp(t *testing.T) {
	if got := SetAdmin("76561199038029163", 0); got != "admin add Steam_76561199038029163 0" {
		t.Errorf("最高权限指令 = %q", got)
	}
	if got := SetAdmin("76561199038029163", 1000); got != "admin add Steam_76561199038029163 1000" {
		t.Errorf("1000 级应为显式授权而非移除：%q", got)
	}
}

func TestPlayerCommands_MatchV34Syntax(t *testing.T) {
	cases := map[string]struct {
		got  string
		want string
	}{
		"give 带品质":  {GiveItem("171", "ammo9mmBullet", 50, 6), "give 171 ammo9mmBullet 50 6"},
		"give 省略品质": {GiveItem("171", "ammo9mmBullet", 50, 0), "give 171 ammo9mmBullet 50"},
		"传送到坐标":     {TeleportPlayer("171", -68.5, -1, 453.25), "teleportplayer 171 -69 -1 453"},
		"坐标取整":      {TeleportPlayer("171", 1024.6, 41.2, -0.4), "teleportplayer 171 1025 41 0"},
		"传送到玩家":     {TeleportPlayerTo("171", "172"), "teleportplayer 171 172"},
		"击杀":        {KillPlayer("171"), "kill 171"},
		"给经验":       {GiveXP("171", 5000), "givexp 171 5000"},
		"施加 Buff":   {ApplyBuff("171", "buffInjurySprain"), "buffplayer 171 buffInjurySprain"},
		"移除 Buff":   {RemoveBuff("171", "buffInjurySprain"), "debuffplayer 171 buffInjurySprain"},
		"私聊保留空格":    {PrivateMessage("171", "来一下 出生点"), `pm 171 "来一下 出生点"`},
	}
	for name, item := range cases {
		if item.got != item.want {
			t.Errorf("%s = %q，期望 %q", name, item.got, item.want)
		}
	}
}
