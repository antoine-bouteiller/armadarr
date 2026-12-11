package requests

import (
	"context"
	"sync"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests/internal/sqlc"
)

// ListMyRequests reads only the caller's requests in newest-first order.
func (r *Requests) ListMyRequests(ctx context.Context, caller Caller) ([]Item, error) {
	email, login := caller.identity()
	return r.listRequests(ctx, sqlc.ListRequestsParams{Email: email, Login: login})
}

// ListRequests reads every request, including its requester and deciding login.
func (r *Requests) ListRequests(ctx context.Context) ([]Item, error) {
	return r.listRequests(ctx, sqlc.ListRequestsParams{AllRequesters: true})
}

func (r *Requests) listRequests(ctx context.Context, params sqlc.ListRequestsParams) ([]Item, error) {
	rows, err := r.queries.ListRequests(ctx, params)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := make(map[library.MediaKind][]int32)
	for _, row := range rows {
		key := requestKey(row.MediaRequest)
		ids[key.Kind] = append(ids[key.Kind], key.TMDBID)
	}
	posters := make(map[TitleKey]Poster)
	for kind, tmdbIDs := range ids {
		stored, err := r.catalog.CatalogTitles(ctx, kind, tmdbIDs)
		if err != nil {
			return nil, err
		}
		for id, title := range stored {
			key := TitleKey{Kind: kind, TMDBID: id}
			posters[key] = catalogPoster(key, title)
		}
	}
	var missing []Poster
	for _, row := range rows {
		key := requestKey(row.MediaRequest)
		if _, found := posters[key]; !found {
			poster := Poster{Key: key}
			posters[key] = poster
			missing = append(missing, poster)
		}
	}
	if len(missing) != 0 {
		_, language, err := r.foreignLanguage(ctx)
		if err != nil {
			return nil, err
		}
		r.enrichListPosters(ctx, missing, language)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, poster := range missing {
			posters[poster.Key] = poster
		}
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		item := storedItem(row.MediaRequest, row.Seasons)
		item.Title, item.Requester = posters[item.Title.Key], row.Requester
		items = append(items, item)
	}
	return items, nil
}

func (r *Requests) enrichListPosters(ctx context.Context, posters []Poster, language string) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	limit := make(chan struct{}, 4)
	var wg sync.WaitGroup
schedule:
	for i, poster := range posters {
		select {
		case <-ctx.Done():
			break schedule
		case limit <- struct{}{}:
		}
		wg.Go(func() {
			defer func() { <-limit }()
			if ctx.Err() != nil {
				return
			}
			summary, err := r.tmdb.TitleSummary(ctx, providerKind(poster.Key.Kind), poster.Key.TMDBID, language)
			if err != nil {
				stop()
				return
			}
			poster.Name, poster.Year, poster.ImagePath = resultFields(summary)
			posters[i] = poster
		})
	}
	wg.Wait()
}

func (r *Requests) readReference(ctx context.Context, key TitleKey, language string) (Poster, int, error) {
	poster := Poster{Key: key}
	if key.Kind == library.MediaMovie {
		movie, err := r.tmdb.Movie(ctx, int(key.TMDBID), language)
		if err != nil {
			return poster, 0, tmdbError(err, true)
		}
		poster.Name, poster.Year, poster.ImagePath = movie.Title, yearOf(movie.ReleaseDate), movie.PosterPath
		return poster, 0, nil
	}
	show, err := r.tmdb.Series(ctx, int(key.TMDBID), language)
	if err != nil {
		return poster, 0, tmdbError(err, true)
	}
	poster.Name, poster.Year, poster.ImagePath = show.Name, yearOf(show.FirstAirDate), show.PosterPath
	return poster, show.ExternalIDs.TVDBID, nil
}
