package library

import (
	"context"
	"fmt"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

var mediaManagementKey = settings.JSON[MediaManagement]("library.media_management")

// Import modes publish a finished download into the library.
const (
	ImportModeHardlink = "hardlink"
	ImportModeCopy     = "copy"
)

// MediaManagement is how the importer publishes files. Hardlink never falls back to copying.
type MediaManagement struct {
	ImportMode string `json:"import_mode"`
}

// MediaManagement returns the stored setting, or hardlink when it was never set.
func (l *Library) MediaManagement(ctx context.Context) (MediaManagement, error) {
	value, err := mediaManagementKey.Get(ctx, l.store.settings)
	if err != nil {
		return MediaManagement{}, err
	}
	if value.ImportMode == "" {
		value.ImportMode = ImportModeHardlink
	}
	return value, nil
}

// UpdateMediaManagement validates and stores the setting.
func (l *Library) UpdateMediaManagement(ctx context.Context, value MediaManagement) error {
	if value.ImportMode != ImportModeHardlink && value.ImportMode != ImportModeCopy {
		return fmt.Errorf("%w: unsupported import mode %q", ErrInvalidArgument, value.ImportMode)
	}
	return mediaManagementKey.Set(ctx, l.store.settings, value)
}
