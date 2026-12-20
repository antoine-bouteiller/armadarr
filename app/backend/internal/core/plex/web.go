package plex

import (
	"context"
	"net/url"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex/internal/sqlc"
)

// WebURL returns the Plex Web page of a catalog title, or "" while the title has no Plex item on the selected server.
func (d *Domain) WebURL(ctx context.Context, kind library.MediaKind, id int32) (string, error) {
	link, err := d.store.load(ctx)
	if err != nil || link.Server == nil {
		return "", err
	}
	params := sqlc.RatingKeyParams{MovieID: id}
	if kind == library.MediaSeries {
		params = sqlc.RatingKeyParams{SeriesID: id}
	}
	key, err := sqlc.New(d.store.pool).RatingKey(ctx, params)
	if err != nil || key == "" {
		return "", err
	}
	return "https://app.plex.tv/desktop/#!/server/" + url.PathEscape(link.Server.MachineIdentifier) +
		"/details?key=" + url.QueryEscape("/library/metadata/"+key), nil
}
