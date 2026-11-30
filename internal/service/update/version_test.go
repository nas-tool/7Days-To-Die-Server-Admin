package update

import "testing"

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  int
	}{
		{"v1.2.3", "v1.2.2", 1},
		{"v1.2.3", "1.2.3", 0},
		{"v2.0.0", "v1.9.9", 1},
		{"v1.0.0", "v1.0.1", -1},
		{"dev", "v0.0.0", 0},
		{"v1.3.0-beta.1", "v1.2.9", 1},
		{"", "v1.0.0", -1},
	}
	for _, item := range cases {
		if got := compareVersions(item.left, item.right); got != item.want {
			t.Fatalf("compareVersions(%q, %q) = %d, want %d", item.left, item.right, got, item.want)
		}
	}
}
