package main

import "testing"

func TestResizeMargins(t *testing.T) {
	for _, v := range [][3]int32{
		{0, 0, 13}, {100, 3, 12}, {795, 0, 14},
		{1, 200, 10}, {20, 10, 1}, {799, 240, 11},
		{4, 549, 16}, {70, 547, 15}, {795, 545, 17},
	} {
		if hit := resizeHit(v[0], v[1], 800, 550, 5); hit != uintptr(v[2]) {
			t.Fatalf("position %v returned %d", v[:2], hit)
		}
	}
}
