package main

import (
	"io/fs"
	"math"
	"testing"
)

func TestMemoryBytesIsUnknownWhenItDoesNotFitAnInt64(t *testing.T) {
	tests := []struct {
		n    uint64
		want int64
	}{
		{16 << 30, 16 << 30},
		{math.MaxInt64, math.MaxInt64},
		{math.MaxInt64 + 1, 0},
	}
	for _, tt := range tests {
		if got := memoryBytes(tt.n); got != tt.want {
			t.Errorf("memoryBytes(%d) = %d, want %d", tt.n, got, tt.want)
		}
	}
}

func TestCgroupLoweredTakesTheSmallerOfTheMachineAndItsCgroup(t *testing.T) {
	const physical = int64(8) << 30
	tests := []struct {
		name  string
		files map[string]string
		want  int64
	}{
		{"no cgroup file", map[string]string{}, physical},
		{"a cgroup with no limit", map[string]string{"/proc/self/cgroup": "0::/\n", "/sys/fs/cgroup/memory.max": "max\n"}, physical},
		{"a limit below the machine", map[string]string{"/proc/self/cgroup": "0::/\n", "/sys/fs/cgroup/memory.max": "2147483648\n"}, 2 << 30},
		{"a limit above the machine", map[string]string{"/proc/self/cgroup": "0::/\n", "/sys/fs/cgroup/memory.max": "17179869184\n"}, physical},
		{"a cgroup v1 container, whose own cgroup is mounted at the root", map[string]string{
			"/proc/self/cgroup":                 "4:memory:/docker/abc\n",
			"/sys/fs/cgroup/memory/memory.stat": "cache 0\nhierarchical_memory_limit 4294967296\n",
		}, 4 << 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			readFile := func(name string) ([]byte, error) {
				if text, ok := tt.files[name]; ok {
					return []byte(text), nil
				}
				return nil, fs.ErrNotExist
			}
			if got := cgroupLowered(physical, readFile); got != tt.want {
				t.Fatalf("cgroupLowered = %d, want %d", got, tt.want)
			}
		})
	}
}
