package engine

import (
	"testing"
	"time"
)

func TestMoveTimeForNPS(t *testing.T) {
	cases := []struct {
		nps  float64
		want time.Duration
	}{
		{0, time.Second},
		{100_000, time.Second},
		{500_000, time.Second},
		{8_000_000, 5 * time.Second},
		{50_000_000, 5 * time.Second},
	}
	for _, c := range cases {
		if got := MoveTimeForNPS(c.nps); got != c.want {
			t.Errorf("MoveTimeForNPS(%v) = %v, want %v", c.nps, got, c.want)
		}
	}
	mid := MoveTimeForNPS(4_250_000)
	if mid <= time.Second || mid >= 5*time.Second {
		t.Errorf("mid-range nps should map inside the adaptive range, got %v", mid)
	}
}

func TestMoveTimeForCPUs(t *testing.T) {
	if got := MoveTimeForCPUs(1); got != time.Second {
		t.Errorf("1 cpu = %v", got)
	}
	if got := MoveTimeForCPUs(16); got != 4*time.Second {
		t.Errorf("16 cpus = %v", got)
	}
	if got := MoveTimeForCPUs(64); got != 5*time.Second {
		t.Errorf("64 cpus = %v", got)
	}
}
