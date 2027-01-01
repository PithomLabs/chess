package system

import (
	"path/filepath"
	"testing"
)

func TestThreadsFor(t *testing.T) {
	cases := map[int]int{1: 1, 2: 1, 4: 3, 16: 8, 64: 8}
	for cpus, want := range cases {
		if got := ThreadsFor(cpus); got != want {
			t.Errorf("ThreadsFor(%d) = %d, want %d", cpus, got, want)
		}
	}
}

func TestHashMBFor(t *testing.T) {
	cases := []struct {
		total, available, want int
	}{
		{0, 0, 64},
		{8192, 8192, 512},
		{100_000, 100_000, 2048},
		{1024, 1024, 64},
		{16384, 512, 128}, // capped by available memory
	}
	for _, c := range cases {
		if got := HashMBFor(c.total, c.available); got != c.want {
			t.Errorf("HashMBFor(%d, %d) = %d, want %d", c.total, c.available, got, c.want)
		}
	}
}

func TestDefaultDataDirUsesXDG(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/xdg-test")
	got, err := DefaultDataDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/tmp/xdg-test", AppName)
	if got != want {
		t.Errorf("DefaultDataDir() = %q, want %q", got, want)
	}
}

func TestResolveDirs(t *testing.T) {
	d := ResolveDirs("/data/app")
	if d.Root != "/data/app" || d.Engines != "/data/app/engines" || d.Config != "/data/app/config" || d.Tmp != "/data/app/tmp" {
		t.Errorf("unexpected layout: %+v", d)
	}
}

func TestParseCPUFlags(t *testing.T) {
	avx2 := ParseCPUFlags("flags\t\t: fpu mmx sse sse2 avx avx2 bmi2 popcnt")
	if !avx2.AVX2 || avx2.AVX512 {
		t.Errorf("avx2-only flags parsed as %+v", avx2)
	}
	avx512 := ParseCPUFlags("flags\t\t: avx2 avx512f avx512bw")
	if !avx512.AVX2 || !avx512.AVX512 {
		t.Errorf("avx512 flags parsed as %+v", avx512)
	}
	none := ParseCPUFlags("flags\t\t: fpu mmx sse")
	if none.AVX2 || none.AVX512 {
		t.Errorf("plain flags parsed as %+v", none)
	}
}

func TestEnsureDirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nested", "app")
	d := ResolveDirs(root)
	if err := EnsureDirs(d); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{d.Root, d.Engines, d.Config, d.Tmp} {
		if fi, err := filepath.Glob(dir); err != nil || len(fi) == 0 {
			t.Errorf("directory %s not created", dir)
		}
	}
}
