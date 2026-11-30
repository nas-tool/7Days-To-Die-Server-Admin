package game

import "testing"

func TestParseChat_V2Format(t *testing.T) {
	line := "2026-11-27T05:45:02 12013.830 INF Chat (from 'Leon', entity id '171', to 'Global'): 有人吗"
	message, ok := ParseChat(line)
	if !ok {
		t.Fatal("应解析成功")
	}
	if message.Name != "Leon" || message.EntityID != 171 || message.Message != "有人吗" || message.Target != "Global" {
		t.Fatalf("解析结果不符：%+v", message)
	}
	if message.System {
		t.Error("玩家发言不应标记为系统消息")
	}
}

func TestParseChat_ServerBroadcast(t *testing.T) {
	line := "2026-11-27T05:45:02 12013.830 INF Chat (from '-non-player-', entity id '-1', to 'Global'): 面板测试消息"
	message, ok := ParseChat(line)
	if !ok {
		t.Fatal("应解析成功")
	}
	if !message.System || message.EntityID != -1 || message.Message != "面板测试消息" {
		t.Fatalf("解析结果不符：%+v", message)
	}
}

func TestParseChat_PrivateMessageTarget(t *testing.T) {
	line := "Chat (from 'Leon', entity id '171', to 'EntityID(172)'): 偷偷说一句"
	message, ok := ParseChat(line)
	if !ok {
		t.Fatal("应解析成功")
	}
	if message.Target != "EntityID(172)" {
		t.Fatalf("私聊目标 = %q", message.Target)
	}
}

func TestParseChat_IgnoresOtherLines(t *testing.T) {
	cases := []string{
		"2026-11-27T05:39:23 INF Starting to send Localization to EntityID=-1",
		"GMSG: Player 'Leon' joined the game",
		"",
	}
	for _, line := range cases {
		if _, ok := ParseChat(line); ok {
			t.Errorf("不应解析：%q", line)
		}
	}
}
