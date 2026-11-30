package vm

import (
	"errors"
	"testing"
)

func TestValidateMounts(t *testing.T) {
	ok := Mount{Host: "/repo", Guest: "/mnt/repo", ReadOnly: true}
	if err := ValidateMounts(nil); err != nil {
		t.Fatalf("nil: %v", err)
	}
	if err := ValidateMounts([]Mount{ok, {Host: "/b", Guest: "/mnt/b", ReadOnly: true}}); err != nil {
		t.Fatalf("valid: %v", err)
	}
	many := make([]Mount, MaxMounts+1)
	for i := range many {
		many[i] = Mount{Host: "/h", Guest: "/g" + string(rune('a'+i)), ReadOnly: true}
	}
	cases := []struct {
		name string
		ms   []Mount
		want error
	}{
		{"writable", []Mount{{Host: "/a", Guest: "/b"}}, ErrNotSupported},
		{"relative host", []Mount{{Host: "a", Guest: "/b", ReadOnly: true}}, ErrInvalid},
		{"relative guest", []Mount{{Host: "/a", Guest: "b", ReadOnly: true}}, ErrInvalid},
		{"dotdot", []Mount{{Host: "/a/../etc", Guest: "/b", ReadOnly: true}}, ErrInvalid},
		{"guest root", []Mount{{Host: "/a", Guest: "/", ReadOnly: true}}, ErrInvalid},
		{"overlap same", []Mount{ok, ok}, ErrInvalid},
		{"overlap nested", []Mount{ok, {Host: "/x", Guest: "/mnt/repo/sub", ReadOnly: true}}, ErrInvalid},
		{"too many", many, ErrInvalid},
	}
	for _, c := range cases {
		if err := ValidateMounts(c.ms); !errors.Is(err, c.want) {
			t.Errorf("%s: err=%v want %v", c.name, err, c.want)
		}
	}
	// 前缀相同但不是子路径，不算重叠。
	if err := ValidateMounts([]Mount{ok, {Host: "/x", Guest: "/mnt/repo2", ReadOnly: true}}); err != nil {
		t.Fatalf("sibling prefix: %v", err)
	}
}

func TestRejectMounts(t *testing.T) {
	if err := RejectMounts(nil); err != nil {
		t.Fatal(err)
	}
	if err := RejectMounts([]Mount{{}}); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("got %v", err)
	}
}
