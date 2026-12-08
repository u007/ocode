package localhub

import (
	"runtime"
	"testing"
)

// TestHostHasUnifiedGPU pins the non-darwin answer to false. On darwin it checks
// the rule itself: arm64 builds, and amd64 builds on an Apple silicon kernel.
func TestHostHasUnifiedGPU(t *testing.T) {
	if runtime.GOOS != "darwin" {
		if HostHasUnifiedGPU() {
			t.Fatal("HostHasUnifiedGPU off darwin = true, want false")
		}
		if platformAppleSilicon() {
			t.Fatal("platformAppleSilicon off darwin = true, want false")
		}
		return
	}
	want := runtime.GOARCH == "arm64" || platformAppleSilicon()
	if got := HostHasUnifiedGPU(); got != want {
		t.Fatalf("HostHasUnifiedGPU on darwin/%s = %v, want %v", runtime.GOARCH, got, want)
	}
}

// largestWeightWithin returns the largest weight whose figure is <= limit. Every
// figure is monotonic in the weight, so a binary search finds it.
func largestWeightWithin(limit uint64, figure func(uint64) uint64) uint64 {
	lo, hi := uint64(0), limit
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		if figure(mid) <= limit {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func TestClassifyFit(t *testing.T) {
	// Unified-memory boundaries on a 32 GiB machine. Required = w + w/20 and
	// Ideal = w + w/10 + gib. The weights are derived from NeedsFor, not
	// hardcoded, and each derivation is checked against the figure it targets.
	const total uint64 = 32 * gib
	const budget = total * unifiedBudgetPercent / 100
	requiredOf := func(w uint64) uint64 { return NeedsFor(w, true).Required }
	idealOf := func(w uint64) uint64 { return NeedsFor(w, true).Ideal }

	wRequiredAtTotal := largestWeightWithin(total, requiredOf)
	wRequiredOverTotal := wRequiredAtTotal + 1
	wIdealOverTotal := uint64(29 * gib)
	wIdealAtBudget := largestWeightWithin(budget, idealOf)

	if got := requiredOf(wRequiredAtTotal); got != total {
		t.Fatalf("boundary weight: Required = %d, want exactly total %d", got, total)
	}
	if got := requiredOf(wRequiredOverTotal); got != total+1 {
		t.Fatalf("boundary weight: Required = %d, want total+1 = %d", got, total+1)
	}
	if n := NeedsFor(wIdealOverTotal, true); n.Ideal <= total || n.Required > total {
		t.Fatalf("29 GiB weight: Ideal %d must exceed total %d while Required %d fits", n.Ideal, total, n.Required)
	}
	if got := idealOf(wIdealAtBudget); got > budget {
		t.Fatalf("budget weight: Ideal = %d exceeds GPU budget %d", got, budget)
	}

	tests := []struct {
		name    string
		weights uint64
		total   uint64
		unified bool
		want    Fit
	}{
		{"total unknown gives unknown", 4 * gib, 0, true, ""},
		{"total unknown on RAM-only gives unknown", 4 * gib, 0, false, ""},
		{"unified full: ideal within 78% budget", 4 * gib, total, true, FitFull},
		{"unified partial: fits RAM, exceeds GPU budget", 26 * gib, total, true, FitPartial},
		{"unified too large: required exceeds total", 31 * gib, total, true, FitTooLarge},
		{"RAM-only fits gives no claim", 4 * gib, 16 * gib, false, ""},
		{"RAM-only too large", 15 * gib, 16 * gib, false, FitTooLarge},
		{"unified boundary a: required == total, partial", wRequiredAtTotal, total, true, FitPartial},
		{"unified boundary b: required == total+1, too large", wRequiredOverTotal, total, true, FitTooLarge},
		{"unified boundary c: ideal > total, required fits, partial", wIdealOverTotal, total, true, FitPartial},
		{"unified boundary d: ideal at or under GPU budget, full", wIdealAtBudget, total, true, FitFull},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyFit(tt.weights, tt.total, tt.unified); got != tt.want {
				t.Fatalf("ClassifyFit(%d, %d, %v) = %q, want %q", tt.weights, tt.total, tt.unified, got, tt.want)
			}
		})
	}
}

func TestNeedsFor(t *testing.T) {
	weights := uint64(20 * gib)
	unified := NeedsFor(weights, true)
	if want := weights + weights/20; unified.Required != want {
		t.Errorf("unified Required = %d, want %d", unified.Required, want)
	}
	if want := weights + weights/10 + gib; unified.Ideal != want {
		t.Errorf("unified Ideal = %d, want %d", unified.Ideal, want)
	}
	if unified.RAM != unified.Required {
		t.Errorf("unified RAM = %d, want Required %d", unified.RAM, unified.Required)
	}
	ramOnly := NeedsFor(weights, false)
	if ramOnly.RAM != ramOnly.Ideal {
		t.Errorf("RAM-only RAM = %d, want Ideal %d", ramOnly.RAM, ramOnly.Ideal)
	}
}

func TestMeminfoTotal(t *testing.T) {
	got, err := meminfoTotal([]byte("MemFree:  100 kB\nMemTotal:       16318044 kB\nMemAvailable: 9 kB\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := uint64(16318044 * 1024); got != want {
		t.Fatalf("MemTotal = %d, want %d", got, want)
	}
	if _, err := meminfoTotal([]byte("MemFree: 1 kB\n")); err == nil {
		t.Fatal("missing MemTotal: want an error")
	}
}
