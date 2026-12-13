package system_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/system"
)

func TestSampleHostCPUAndMemory(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "stat", `cpu 100 10 40 800 30 8 7 5 12 2
cpu0 25 2 10 200
cpu1 25 2 10 200
cpu2 25 2 10 200
cpu3 25 4 10 200
intr 123
`)
	writeProc(t, root, "meminfo", "MemTotal: 16777216 kB\nMemFree: 1048576 kB\nMemAvailable: 10485760 kB\n")
	monitor := system.New(root, nil)
	initial, prev := monitor.Sample(t.Context(), system.CPUCounters{})
	if initial.CPUUsage != nil {
		t.Fatalf("CPU usage without a baseline = %v, want unset", *initial.CPUUsage)
	}
	writeProc(t, root, "stat", `cpu 113 11 43 870 35 10 11 7 21 3
cpu0 29 2 10 217
cpu1 28 2 11 217
cpu2 28 2 11 218
cpu3 28 5 11 218
intr 160
`)
	status, _ := monitor.Sample(t.Context(), prev)
	if status.CPUUsage == nil || *status.CPUUsage != 0.25 || status.CPUCores != 4 {
		t.Errorf("CPU usage = %v, cores = %d; want 0.25 and 4", status.CPUUsage, status.CPUCores)
	}
	if status.MemoryUsedBytes != 6<<30 || status.MemoryTotalBytes != 16<<30 {
		t.Errorf("memory used/total = %d/%d bytes; want 6/16 GiB", status.MemoryUsedBytes, status.MemoryTotalBytes)
	}
}

func writeProc(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSampleVisibleFilesystems(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "self/mountinfo", `42 41 0:33 / /home rw - tmpfs tmpfs rw
30 25 259:1 / / rw - ext4 /dev/root rw
32 30 259:1 /nix/store /nix/store ro - ext4 /dev/root rw
33 30 0:31 / /run rw - tmpfs tmpfs rw
34 30 0:32 / /proc rw - proc proc rw
35 30 0:52 / /mnt/media rw - nfs4 server:/share rw
36 30 259:3 / /mnt/my\040disk rw - ext4 /dev/data rw
37 30 7:0 / /snap/example rw - squashfs /dev/loop0 ro
38 30 259:5 / /boot rw - vfat /dev/nvme0n1p1 rw
39 30 0:60 / /var/lib/containers/storage/overlay/abc/merged rw - overlay overlay rw
41 30 259:2 / /home rw - ext4 /dev/home rw
43 41 259:4 / /home/media rw - ext4 /dev/hidden rw
`)
	probes := map[string]system.Usage{
		"/":            {Blocks: 100, FreeBlocks: 40, AvailableBlocks: 30, FragmentSize: 4096},
		"/mnt/media":   {Blocks: 200, FreeBlocks: 90, AvailableBlocks: 70, FragmentSize: 1024},
		"/mnt/my disk": {Blocks: 50, FreeBlocks: 25, AvailableBlocks: 20, FragmentSize: 512},
	}
	monitor := system.New(root, func(path string) (system.Usage, error) {
		usage, ok := probes[path]
		if !ok {
			t.Errorf("probed excluded mount %q", path)
		}
		return usage, nil
	})
	status, _ := monitor.Sample(t.Context(), system.CPUCounters{})
	want := []system.Filesystem{
		{MountPoint: "/", FSType: "ext4", SizeBytes: 409600, UsedBytes: 245760, AvailableBytes: 122880},
		{MountPoint: "/mnt/media", FSType: "nfs4", SizeBytes: 204800, UsedBytes: 112640, AvailableBytes: 71680},
		{MountPoint: "/mnt/my disk", FSType: "ext4", SizeBytes: 25600, UsedBytes: 12800, AvailableBytes: 10240},
	}
	if !slices.Equal(status.Filesystems, want) {
		t.Errorf("filesystems = %+v; want %+v", status.Filesystems, want)
	}
}

func TestSampleMissingOrInvalidMemAvailableLeavesMemoryUnknown(t *testing.T) {
	for _, tc := range []struct{ name, line string }{
		{"missing", ""},
		{"invalid", "MemAvailable: invalid kB\n"},
		{"above total", "MemAvailable: 8 kB\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeProc(t, root, "meminfo", "MemTotal: 4 kB\nMemFree: 2 kB\n"+tc.line)
			status, _ := system.New(root, nil).Sample(t.Context(), system.CPUCounters{})
			if status.MemoryUsedBytes != 0 || status.MemoryTotalBytes != 0 {
				t.Errorf("memory used/total = %d/%d, want both zero for unknown memory", status.MemoryUsedBytes, status.MemoryTotalBytes)
			}
		})
	}
}

func TestSampleReportsUnrepresentableSizesAsUnavailable(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "self/mountinfo", "30 25 259:1 / / rw - ext4 /dev/root rw\n")
	for name, usage := range map[string]system.Usage{
		"unsigned overflow":     {Blocks: 1 << 53, FragmentSize: 4096},
		"signed overflow":       {Blocks: 1 << 51, FragmentSize: 4096},
		"free exceeds capacity": {Blocks: 1, FreeBlocks: 2, FragmentSize: 4096},
	} {
		t.Run(name, func(t *testing.T) {
			monitor := system.New(root, func(string) (system.Usage, error) { return usage, nil })
			status, _ := monitor.Sample(t.Context(), system.CPUCounters{})
			if !slices.Equal(status.Filesystems, []system.Filesystem{{MountPoint: "/", FSType: "ext4", Unavailable: true}}) {
				t.Fatalf("unrepresentable filesystem = %+v; want unavailable", status.Filesystems)
			}
		})
	}
}

func TestSampleOmitsHiddenAndEmptyMountsButKeepsProbeErrors(t *testing.T) {
	root := t.TempDir()
	writeProc(t, root, "self/mountinfo", `30 25 259:1 / / rw - ext4 /dev/root rw
31 30 259:3 / /mnt/subdir rw - ext4 /dev/hidden rw
32 30 0:40 / /mnt rw - tmpfs tmpfs rw
33 32 0:52 / /mnt/remote rw - nfs4 server:/share rw
34 30 0:12 / /empty rw - fuse.example example rw
`)
	monitor := system.New(root, func(path string) (system.Usage, error) {
		switch path {
		case "/":
			return system.Usage{Blocks: 20, FreeBlocks: 10, AvailableBlocks: 5, FragmentSize: 1024}, nil
		case "/mnt/remote":
			return system.Usage{}, fs.ErrPermission
		case "/empty":
			return system.Usage{FragmentSize: 1024}, nil
		default:
			t.Errorf("probed hidden mount %q", path)
			return system.Usage{}, fs.ErrNotExist
		}
	})
	status, _ := monitor.Sample(t.Context(), system.CPUCounters{})
	want := []system.Filesystem{
		{MountPoint: "/", FSType: "ext4", SizeBytes: 20480, UsedBytes: 10240, AvailableBytes: 5120},
		{MountPoint: "/mnt/remote", FSType: "nfs4", Unavailable: true},
	}
	if !slices.Equal(status.Filesystems, want) {
		t.Errorf("filesystems = %+v; want %+v", status.Filesystems, want)
	}
}
