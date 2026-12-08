//go:build !darwin

package localhub

import "runtime"

// platformMemoryBytes reads /proc/meminfo on Linux. Other platforms have no
// reader yet, so they report 0 (unknown).
func platformMemoryBytes() (uint64, error) {
	if runtime.GOOS == "linux" {
		return linuxMemoryBytes()
	}
	return 0, nil
}

// platformAppleSilicon is false off darwin, where no unified GPU is claimed.
func platformAppleSilicon() bool {
	return false
}
