package tool

import (
	"os/exec"
	"strings"
	"testing"
)

// A finished record must not keep its *exec.Cmd: cmd.Stdin pins the whole input
// (each remote config sync is ~20 MB) for the life of the process.
func TestProcessSupervisorReleasesCmdOnTerminal(t *testing.T) {
	marks := map[string]func(s *ProcessSupervisor, id string, pid int) bool{
		"MarkExited":    func(s *ProcessSupervisor, id string, _ int) bool { return s.MarkExited(id, 0) },
		"MarkKilled":    func(s *ProcessSupervisor, id string, _ int) bool { return s.MarkKilled(id, 1) },
		"MarkExitedPID": func(s *ProcessSupervisor, id string, pid int) bool { return s.MarkExitedPID(id, pid, 0) },
		"MarkKilledPID": func(s *ProcessSupervisor, id string, pid int) bool { return s.MarkKilledPID(id, pid, 1) },
	}
	for name, mark := range marks {
		t.Run(name, func(t *testing.T) {
			sup := NewProcessSupervisor(ProcessSupervisorOptions{})
			cmd := exec.Command("cat")
			cmd.Stdin = strings.NewReader("payload")
			rec, err := StartSupervised(sup, cmd, ProcessRegistration{ID: name, Kind: ProcessKindRemote})
			if err != nil {
				t.Fatalf("start: %v", err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("wait: %v", err)
			}
			if !mark(sup, name, rec.PID) {
				t.Fatal("mark returned false")
			}
			child, ok := sup.child(name)
			if !ok {
				t.Fatal("record missing")
			}
			if child.command() != nil {
				t.Fatal("finished record still holds its *exec.Cmd")
			}
		})
	}
}
