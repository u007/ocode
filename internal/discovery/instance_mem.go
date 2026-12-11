package discovery

import (
	"fmt"

	gopsprocess "github.com/shirou/gopsutil/v4/process"

	"github.com/u007/ocode/internal/tool"
)

// RSSBytes returns the resident set size (physical memory currently in use)
// of the process with the given OS pid, in bytes. Uses gopsutil so this works
// identically on macOS, Linux, and Windows — a local chat model instance can
// be llama.cpp (native binary) or mlx_lm.server (Python), and shelling out to
// `ps`/`tasklist` per-OS would need separate parsing for each.
func RSSBytes(pid int) (uint64, error) {
	proc, err := gopsprocess.NewProcess(int32(pid))
	if err != nil {
		return 0, err
	}
	mem, err := proc.MemoryInfo()
	if err != nil {
		return 0, err
	}
	return mem.RSS, nil
}

// treeRSSBytes sums RSS over pid's whole descendant tree (pid included). A
// spawned local-model server runs under the parent-monitor wrapper
// (tool.WrapWithParentMonitor), so the recorded InstanceInfo.PID is the
// wrapper shell, not llama-server/mlx itself — reading that one pid reports
// a few MB of shell while the model holds gigabytes in its child. Children
// that exit mid-walk are skipped; an error happens only when pid itself is
// unreadable.
func treeRSSBytes(pid int) (uint64, error) {
	root, err := gopsprocess.NewProcess(int32(pid))
	if err != nil {
		return 0, err
	}
	var total uint64
	seen := map[int32]bool{}
	var walk func(p *gopsprocess.Process)
	walk = func(p *gopsprocess.Process) {
		if seen[p.Pid] {
			return
		}
		seen[p.Pid] = true
		if mem, err := p.MemoryInfo(); err == nil {
			total += mem.RSS
		} else {
			// intentionally not logged: a child that exited mid-walk is
			// indistinguishable from a transient read failure here, and
			// the root's own error already returned above.
			_ = err
		}
		children, err := p.Children()
		if err != nil {
			return // leaf, zombie, or exited mid-walk: nothing more below
		}
		for _, c := range children {
			walk(c)
		}
	}
	walk(root)
	return total, nil
}

// ModelInstanceRSS returns the summed RSS of modelID's server process tree.
// It refuses to read a pid this process no longer owns as running: the
// cached InstanceInfo.PID is the wrapper's pid, and once the owning
// registry reports it exited the pid may already have been reused by an
// unrelated process — reporting that process's memory as the model's would
// be worse than reporting nothing. While the registry still reports the
// process running it has not been reaped, so the OS cannot have recycled
// the pid yet.
// shortcut: a tiny race remains — the process can exit and its pid be
// recycled between the status check and the tree read; upgrade only if a
// wrong reading is ever observed (recheck status after the read).
func ModelInstanceRSS(modelID string) (uint64, error) {
	instMu.Lock()
	inst, ok := instances[modelID]
	if !ok {
		instMu.Unlock()
		return 0, fmt.Errorf("no instance record for %q", modelID)
	}
	pid, procID, procs := inst.info.PID, inst.processID, inst.procs
	instMu.Unlock()

	if pid == 0 || procID == "" || procs == nil {
		return 0, fmt.Errorf("instance %q was not spawned by this process", modelID)
	}
	status, err := procs.ProcessStatus(procID)
	if err != nil {
		return 0, fmt.Errorf("instance %q process %s: %w", modelID, procID, err)
	}
	if status != tool.ProcRunning {
		return 0, fmt.Errorf("instance %q process %s is %s, not running", modelID, procID, status)
	}
	return treeRSSBytes(pid)
}
