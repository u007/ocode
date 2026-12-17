package sync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/u007/ocode/internal/auth"
)

type pullResponse struct {
	Version int    `json:"version"`
	Blob    string `json:"blob"`
}

// Pull fetches the latest blob from the server, merges it with the local
// state using the snapshot as the merge base, and writes the result to the
// local config file. It is intended to run once at startup (or after login)
// to pull any changes made on another machine.
func (c *Client) Pull(ctx context.Context, blob BlobType) error {
	token, ok, err := LoadToken()
	if err != nil {
		return fmt.Errorf("load sync token: %w", err)
	}
	if !ok {
		return nil // not logged in
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/ocode/sync/"+string(blob), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	res, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}

	if res.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return fmt.Errorf("pull returned status %d: %s", res.StatusCode, string(respBody))
	}

	var out pullResponse
	if err := c.decode(res, &out); err != nil {
		return err
	}
	if out.Blob == "" {
		return nil // nothing synced yet for this user
	}

	snapshotPath, err := SnapshotPath(blob)
	if err != nil {
		return err
	}
	base := readSnapshot(snapshotPath)
	localPath, err := localConfigPathFor(blob)
	if err != nil {
		return fmt.Errorf("resolve local path for %s: %w", blob, err)
	}
	local, err := readLocalConfigFile(localPath)
	if err != nil {
		return fmt.Errorf("read local %s for pull: %w", blob, err)
	}

	merged, err := Merge(blob, base, jsonOrEmptyObject(local), json.RawMessage(out.Blob))
	if err != nil {
		return fmt.Errorf("merge on pull: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0700); err != nil {
		return fmt.Errorf("create local dir for %s: %w", blob, err)
	}
	// Compare-before-write under the per-blob lock (see Push): a local edit
	// that landed between the read above and the write below must not be
	// overwritten. On a move, re-merge against the fresh file so the edit
	// survives instead of being lost.
	mu := blobLock(blob)
	mu.Lock()
	wrote, werr := writeMergedLocalLocked(localPath, jsonOrEmptyObject(local), merged)
	if werr != nil {
		mu.Unlock()
		return werr
	}
	if !wrote {
		fresh, rerr := readLocalConfigFile(localPath)
		if rerr != nil {
			mu.Unlock()
			return rerr
		}
		remerged, merr := Merge(blob, base, fresh, json.RawMessage(out.Blob))
		if merr != nil {
			mu.Unlock()
			return fmt.Errorf("merge on pull after raced edit: %w", merr)
		}
		wrote, werr = writeMergedLocalLocked(localPath, fresh, remerged)
		if werr != nil {
			mu.Unlock()
			return werr
		}
		if !wrote {
			mu.Unlock()
			return fmt.Errorf("pull %s raced a concurrent local edit, will retry next cycle", blob)
		}
		merged = remerged
	}
	mu.Unlock()
	// Refresh auth in-memory cache after direct disk write.
	if blob == BlobTypeAuth {
		if err := auth.LoadStore(); err != nil {
			log.Printf("sync: failed to refresh auth cache after pulling %s: %v", blob, err)
		}
	}
	// Save the REMOTE blob as the snapshot, not the merged result. The
	// snapshot is the merge base for the next pull: if it instead held the
	// merged blob (which folds in local edits), the next pull would treat
	// those local edits as remote changes and revert changed keys or delete
	// new ones. Saving out.Blob (what the server actually had) preserves
	// local edits across repeated pulls.
	if werr := writeSnapshot(snapshotPath, json.RawMessage(out.Blob), out.Version); werr != nil {
		return werr
	}
	return nil
}

func jsonOrEmptyObject(raw []byte) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(raw)
}
