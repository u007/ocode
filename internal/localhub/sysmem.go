package localhub

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Fit says whether a model file fits this machine. The empty Fit means unknown
// or no claim, so the caller shows nothing.
type Fit string

const (
	FitFull     Fit = "full"      // fits the GPU budget: full GPU offload
	FitPartial  Fit = "partial"   // fits RAM but not the GPU budget
	FitTooLarge Fit = "too_large" // exceeds this machine's memory
)

const (
	gib = 1 << 30
	// unifiedBudgetPercent is the share of unified memory Metal lets the GPU
	// use. shortcut: calibrated once on an Apple M1 Max with 32 GiB, where Metal
	// reports recommendedMaxWorkingSetSize = 78% of RAM; upgrade by measuring
	// the same figure on other RAM tiers.
	unifiedBudgetPercent = 78
)

// MemoryNeeds are the three figures shown for one model file, in bytes.
type MemoryNeeds struct {
	// Required is the least VRAM that loads the weights: weights plus a 5%
	// compute buffer.
	Required uint64
	// Ideal is full GPU offload at the default context.
	Ideal uint64
	// RAM is the system memory the model needs. On unified memory that is the
	// same pool as Required; on RAM-only hosts the model runs on CPU, so it is Ideal.
	RAM uint64
}

// NeedsFor returns the memory figures for a model file of weightsBytes.
// shortcut: the KV-cache and compute overhead is a flat 10% plus 1 GiB, not
// read from the GGUF; upgrade by reading the GGUF metadata.
func NeedsFor(weightsBytes uint64, unified bool) MemoryNeeds {
	n := MemoryNeeds{
		Required: weightsBytes + weightsBytes/20,
		Ideal:    weightsBytes + weightsBytes/10 + gib,
	}
	n.RAM = n.Ideal
	if unified {
		n.RAM = n.Required
	}
	return n
}

// ClassifyFit says whether a model file fits this machine. A zero totalBytes
// means the memory is unknown, which gives "". The rule, on both branches:
//   - too_large iff NeedsFor(...).RAM > totalBytes. RAM is Required on unified
//     memory (what must be held to load the model at all) and Ideal on RAM-only
//     hosts, so the RAM-only result is unchanged.
//   - On unified memory, when not too large: full iff Ideal fits the GPU budget
//     (totalBytes * unifiedBudgetPercent / 100), otherwise partial.
//   - Otherwise "". The Linux build is CPU-only and Intel Macs are RAM-only here,
//     so the only claim made there is too_large; anything else is no claim rather
//     than a false offload promise.
func ClassifyFit(weightsBytes, totalBytes uint64, unified bool) Fit {
	if totalBytes == 0 {
		return ""
	}
	needs := NeedsFor(weightsBytes, unified)
	if needs.RAM > totalBytes {
		return FitTooLarge
	}
	if !unified {
		return ""
	}
	if needs.Ideal <= totalBytes*unifiedBudgetPercent/100 {
		return FitFull
	}
	return FitPartial
}

// HostMemoryBytes returns the total physical memory of this machine, or 0 with
// no error when the platform has no reader.
func HostMemoryBytes() (uint64, error) {
	return platformMemoryBytes()
}

// HostHasUnifiedGPU reports whether the GPU shares this machine's RAM, which is
// true only for Apple silicon. An amd64 build under Rosetta 2 runs on Apple
// silicon too, so on darwin the kernel is asked as well (platformAppleSilicon).
func HostHasUnifiedGPU() bool {
	return runtime.GOOS == "darwin" && (runtime.GOARCH == "arm64" || hostAppleSilicon())
}

// hostAppleSilicon caches platformAppleSilicon. The answer cannot change while
// the process runs, and HostHasUnifiedGPU runs on every catalog file request.
var hostAppleSilicon = sync.OnceValue(platformAppleSilicon)

// meminfoTotal parses the MemTotal line of /proc/meminfo, which is in kB.
func meminfoTotal(data []byte) (uint64, error) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 3 && fields[0] == "MemTotal:" && fields[2] == "kB" {
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("localhub: parse MemTotal: %w", err)
			}
			return kb * 1024, nil
		}
	}
	return 0, fmt.Errorf("localhub: no MemTotal line in /proc/meminfo")
}

// linuxMemoryBytes reads MemTotal from /proc/meminfo.
func linuxMemoryBytes() (uint64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, fmt.Errorf("localhub: read /proc/meminfo: %w", err)
	}
	return meminfoTotal(data)
}
