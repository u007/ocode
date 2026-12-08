package localhub

import (
	"log"

	"golang.org/x/sys/unix"
)

// platformMemoryBytes reads hw.memsize, the physical memory in bytes.
func platformMemoryBytes() (uint64, error) {
	return unix.SysctlUint64("hw.memsize")
}

// platformAppleSilicon reports whether the kernel runs on Apple silicon. It sets
// hw.optional.arm64 to 1 there, including for an amd64 process under Rosetta 2.
// A sysctl error is logged and reads as false.
func platformAppleSilicon() bool {
	v, err := unix.SysctlUint32("hw.optional.arm64")
	if err != nil {
		log.Printf("localhub: read hw.optional.arm64: %v", err)
		return false
	}
	return v == 1
}
