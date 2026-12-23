package metrics

import (
	"fmt"
	"syscall"
)

func readDiskStats(path string) (DiskStats, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskStats{}, fmt.Errorf("statfs %s: %w", path, err)
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	used := uint64(0)
	if total >= st.Bfree*bsize {
		used = total - st.Bfree*bsize
	}
	usedPct := 0.0
	if total > 0 {
		usedPct = round1(float64(used) / float64(total) * 100)
	}
	return DiskStats{
		MountPath:   "/",
		TotalBytes:  total,
		UsedBytes:   used,
		FreeBytes:   free,
		UsedPercent: usedPct,
	}, nil
}
