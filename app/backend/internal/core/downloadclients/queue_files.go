package downloadclients

import (
	"context"
	"maps"

	"github.com/google/uuid"
)

// Files lists the files of one item on the session sessionID names. It takes no activity gate and
// may run during a poll. A manifest read across a session replacement is discarded, because it
// describes a client that is no longer the running one.
func (q *Queue) Files(ctx context.Context, clientID int32, sessionID uuid.UUID, itemID string) (Manifest, error) {
	session, err := q.expectedSession(ctx, clientID, sessionID)
	if err != nil {
		return Manifest{}, err
	}
	manifest, err := session.Files(ctx, itemID)
	if err != nil {
		return Manifest{}, err
	}
	q.mu.Lock()
	current := q.currentSession(clientID, sessionID)
	q.mu.Unlock()
	if !current {
		return Manifest{}, ErrSessionChanged
	}
	return manifest, nil
}

func sameImportManifest(inspected, fresh Manifest) bool {
	if inspected.SavePath == "" || inspected.SavePath != fresh.SavePath {
		return false
	}
	before, after := importManifestFiles(inspected.Files), importManifestFiles(fresh.Files)
	return before != nil && after != nil && maps.Equal(before, after)
}

type importManifestFile struct {
	size     int64
	wanted   bool
	complete bool
}

func importManifestFiles(files []ManifestFile) map[string]importManifestFile {
	if len(files) == 0 {
		return nil
	}
	relevant := make(map[string]importManifestFile)
	for _, file := range files {
		wanted := file.Priority > 0
		complete := file.Progress == 1
		if wanted && !complete {
			return nil
		}
		// Deletion affects even skipped paths. A complete one may also be a subtitle companion.
		if _, duplicate := relevant[file.Name]; duplicate {
			return nil
		}
		relevant[file.Name] = importManifestFile{size: file.Size, wanted: wanted, complete: complete}
	}
	return relevant
}
