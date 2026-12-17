package session

import (
	"os"

	"github.com/u007/ocode/internal/agent"
)

// RawTrailingRoundForDir returns the stored tail of the last tool round: the
// assistant row that opened the trailing run of role "tool" rows, then every
// row of that run, in stored order. It reads the RAW transcript, so
// permission and question ask rows are KEPT on purpose; LoadForDir strips
// them, which is why a server cannot see a stored ask through it. The run
// ends at the first row that is not a tool row, so a notice or any other row
// stored after an ask hides that ask, the same rule livePendingAsks applies.
//
// A chat with nothing stored, or with no trailing tool run, returns nil, nil.
// A read failure is returned as an error and is never reported as an empty
// transcript. StoredTranscriptStateForDir is deliberately different: its
// fail-open reads are for the revision poll only.
func RawTrailingRoundForDir(projectRoot, id string) ([]agent.Message, error) {
	id = CanonicalID(id)
	if id == "" {
		return nil, nil
	}
	dir, err := GetStorageDirForPath(projectRoot)
	if err != nil {
		return nil, err
	}
	msgs, err := rawTranscriptForDir(dir, id)
	if err != nil {
		return nil, err
	}
	start := len(msgs)
	for start > 0 && msgs[start-1].Role == "tool" {
		start--
	}
	if start == len(msgs) {
		return nil, nil
	}
	if start > 0 {
		start-- // the assistant row that opened the round
	}
	return append([]agent.Message(nil), msgs[start:]...), nil
}

// rawTranscriptForDir is loadRawMessages with its read failures kept. For a
// legacy .json transcript, loadRawMessages returns nil, nil on any read error
// (permissions, I/O), so a real failure would look like an empty chat. This
// probe runs only when no sqlite or ojsonl file exists, and it returns every
// read error except "not there". loadRawMessages itself is unchanged for its
// other callers.
func rawTranscriptForDir(dir, id string) ([]agent.Message, error) {
	if !storedInSqliteOrOjsonl(dir, id) {
		if _, _, err := readSessionFile(dir, id); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	return loadRawMessages(dir, id)
}

// storedInSqliteOrOjsonl reports whether a sqlite or ojsonl file exists for any
// candidate id of the session, the two formats loadRawMessages reads before it
// falls back to the legacy .json file.
func storedInSqliteOrOjsonl(dir, id string) bool {
	for _, candidate := range sessionCandidateIDs(id) {
		if fileExists(sqliteSessionPath(dir, candidate)) || fileExists(ojsonlSessionPath(dir, candidate)) {
			return true
		}
	}
	return false
}
