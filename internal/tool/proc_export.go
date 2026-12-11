package tool

import "os"

// TerminateProcess is the exported form of terminateProcess: SIGTERM to the
// process, or to its whole group when ownsGroup is true. On Windows this is a
// hard kill (no SIGTERM delivery). Long-lived owners such as internal/velowatch
// signal only the process they started, so the helper is exported rather than
// going through a bare os/exec kill.
func TerminateProcess(proc *os.Process, ownsGroup bool) error {
	return terminateProcess(proc, ownsGroup)
}

// ForceKillProcess is the exported form of forceKillProcess: SIGKILL to the
// process, or to its whole group when ownsGroup is true.
func ForceKillProcess(proc *os.Process, ownsGroup bool) error {
	return forceKillProcess(proc, ownsGroup)
}
