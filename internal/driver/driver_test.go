package driver

import "testing"

func TestStateTransitions_WhenLegal_ExpectAllowed(t *testing.T) {
	cases := []struct {
		from State
		to   State
		want bool
	}{
		{StateUnknown, StateRunning, true},
		{StateStopped, StateStarting, true},
		{StateStarting, StateRunning, true},
		{StateRunning, StateStopping, true},
		{StateStopping, StateStopped, true},
		{StateCrashed, StateStarting, true},
		{StateStopped, StateRunning, false},
		{StateRunning, StateStarting, false},
		{StateStopping, StateRunning, false},
		{StateInstalling, StateRunning, false},
	}
	for _, item := range cases {
		if got := item.from.CanTransitionTo(item.to); got != item.want {
			t.Errorf("%s -> %s 期望 %v，实际 %v", item.from, item.to, item.want, got)
		}
	}
}

func TestStateIsRunning_WhenTransientStates_ExpectCorrect(t *testing.T) {
	if !(StateRunning.IsRunning()) || !(StateStarting.IsRunning()) || !(StateUpdating.IsRunning()) {
		t.Fatal("运行、启动中、更新中都应视为占用中")
	}
	for _, state := range []State{StateStopped, StateStopping, StateCrashed, StateUnknown, StateInstalling} {
		if state.IsRunning() {
			t.Errorf("%s 不应视为运行占用", state)
		}
	}
}

func TestTransitions_WhenEveryState_ExpectAtLeastOneExit(t *testing.T) {
	states := []State{
		StateUnknown, StateInstalling, StateStopped, StateStarting,
		StateRunning, StateStopping, StateUpdating, StateCrashed,
	}
	for _, state := range states {
		if len(transitions[state]) == 0 {
			t.Errorf("%s 没有定义任何合法迁移", state)
		}
	}
}
