package library

import (
	"errors"
	"testing"
)

func TestMediaManagementDefaultsToHardlinkAndRejectsUnknownModes(t *testing.T) {
	catalog := refreshCatalog(newPool(t), "", "")
	ctx := t.Context()

	if got, err := catalog.MediaManagement(ctx); err != nil || got != (MediaManagement{ImportMode: "hardlink"}) {
		t.Fatalf("default media management = %+v, %v", got, err)
	}
	if err := catalog.UpdateMediaManagement(ctx, MediaManagement{ImportMode: "symlink"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("unsupported import mode: %v", err)
	}
	if got, _ := catalog.MediaManagement(ctx); got.ImportMode != "hardlink" {
		t.Fatalf("rejected update stored %+v", got)
	}
	if err := catalog.UpdateMediaManagement(ctx, MediaManagement{ImportMode: "copy"}); err != nil {
		t.Fatal(err)
	}
	if got, err := catalog.MediaManagement(ctx); err != nil || got.ImportMode != "copy" {
		t.Fatalf("stored media management = %+v, %v", got, err)
	}
}
