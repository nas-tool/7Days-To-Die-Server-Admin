package player

import (
	"context"
	"strings"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

type stoppedDriver struct {
	driver.Driver
	state driver.State
}

func (d *stoppedDriver) Kind() string                      { return "native" }
func (d *stoppedDriver) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (d *stoppedDriver) Paths() driver.Paths               { return driver.Paths{} }
func (d *stoppedDriver) Inspect(context.Context) (driver.Status, error) {
	return driver.Status{State: d.state}, nil
}

func TestOnline_WhenServerStopped_ExpectServerNotRunning(t *testing.T) {
	service := New(&env.Env{Driver: &stoppedDriver{state: driver.StateStopped}})
	_, err := service.Online(context.Background())
	if err == nil {
		t.Fatal("服务器未运行时应返回错误")
	}
	if !apperr.Is(err, apperr.CodeServerNotRunning) {
		t.Fatalf("错误码应为 SERVER_NOT_RUNNING，实际 %s", apperr.Code(err))
	}
	if !strings.Contains(err.Error(), "启动服务器") {
		t.Fatalf("错误信息应提示启动服务器，实际 %q", err.Error())
	}
}

func TestOnline_WhenServerCrashed_ExpectServerNotRunning(t *testing.T) {
	service := New(&env.Env{Driver: &stoppedDriver{state: driver.StateCrashed}})
	if _, err := service.Online(context.Background()); !apperr.Is(err, apperr.CodeServerNotRunning) {
		t.Fatalf("崩溃状态也应返回 SERVER_NOT_RUNNING，实际 %v", err)
	}
}

func TestBuildPlayerCommand_RejectsUnsafeInput(t *testing.T) {
	bad := []CommandRequest{
		{Action: "give", Item: "ammo9mmBullet; say hi", Amount: 1},
		{Action: "give", Item: "ammo9mmBullet", Amount: 0},
		{Action: "give", Item: "ammo9mmBullet", Amount: 1, Quality: 9},
		{Action: "teleport", X: 1e9},
		{Action: "pm", Message: ""},
		{Action: "custom", Line: "say 171 hello\nshutdown"},
		{Action: "custom", Line: "admin add 171 0"},
		{Action: "explode"},
	}
	for _, request := range bad {
		if _, err := buildPlayerCommand(request.Action, "171", request, false); err == nil {
			t.Errorf("动作 %s 参数 %+v 应被拒绝", request.Action, request)
		}
	}
}

func TestBuildPlayerCommand_BuildsExpectedLines(t *testing.T) {
	cases := []struct {
		request CommandRequest
		want    string
	}{
		{CommandRequest{Action: "give", Item: "ammo9mmBullet", Amount: 50, Quality: 6}, "give 171 ammo9mmBullet 50 6"},
		{CommandRequest{Action: "teleport", X: -68.5, Y: -1, Z: 453.25}, "teleportplayer 171 -69 -1 453"},
		{CommandRequest{Action: "teleport_to", Target: "172"}, "teleportplayer 171 172"},
		{CommandRequest{Action: "kill"}, "kill 171"},
		{CommandRequest{Action: "xp", Amount: 5000}, "givexp 171 5000"},
		{CommandRequest{Action: "buff", Buff: "buffInjurySprain"}, "buffplayer 171 buffInjurySprain"},
		{CommandRequest{Action: "debuff", Buff: "buffInjurySprain"}, "debuffplayer 171 buffInjurySprain"},
		{CommandRequest{Action: "pm", Message: "来一下 出生点"}, `pm 171 "来一下 出生点"`},
		{CommandRequest{Action: "custom", Line: "give 171 ammo9mmBullet 20"}, "give 171 ammo9mmBullet 20"},
	}
	for _, item := range cases {
		got, err := buildPlayerCommand(item.request.Action, "171", item.request, false)
		if err != nil {
			t.Fatalf("动作 %s 不应报错：%v", item.request.Action, err)
		}
		if got != item.want {
			t.Errorf("动作 %s = %q，期望 %q", item.request.Action, got, item.want)
		}
	}
}
