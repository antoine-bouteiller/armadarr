package requests

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests/internal/sqlc"
)

// Create validates the requested title and seasons, and adds them immediately when approved on submit.
func (r *Requests) Create(ctx context.Context, caller Caller, key TitleKey, seasons []int32, placement Placement) (Item, error) {
	if err := key.validate(); err != nil {
		return Item{}, err
	}
	if (key.Kind == library.MediaSeries) != (len(seasons) > 0) {
		return Item{}, fmt.Errorf("%w: a series needs at least one season and a movie needs none", library.ErrInvalidArgument)
	}
	seasons = slices.Clone(seasons)
	slices.Sort(seasons)
	seasons = slices.Compact(seasons)

	unlock, err := r.locks.acquire(ctx, key)
	if err != nil {
		return Item{}, err
	}
	defer unlock()

	poster, err := r.checkRequest(ctx, key, seasons)
	if err != nil {
		return Item{}, err
	}
	requester, login := caller.identity()
	params := sqlc.InsertRequestParams{RequestedBy: login, Kind: sqlc.MediaKind(key.Kind), TmdbID: key.TMDBID, Status: sqlc.RequestStatusPending}
	var autoApprove bool
	if requester != nil {
		autoApprove, err = r.users.AutoApprove(ctx, *requester, func() (bool, error) {
			defaults, err := r.Defaults(ctx)
			return defaults.AutoApprove, err
		})
		if err != nil {
			return Item{}, err
		}
	}
	approved := caller.Admin || autoApprove
	var libraryID int32
	if approved {
		libraryID, err = r.add(ctx, key, seasons, placement)
		if err != nil {
			return Item{}, err
		}
		ctx = context.WithoutCancel(ctx)
		poster.InLibrary = poster.InLibrary || libraryID != 0
		params.Status = sqlc.RequestStatusApproved
		if caller.Admin {
			params.DecidedBy = &caller.Login
		}
	}

	var item Item
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		queries := r.queries.WithTx(tx)
		if requester != nil {
			userID, _, err := r.users.WithTx(tx).Ensure(ctx, *requester, func() (bool, error) { return autoApprove, nil })
			if err != nil {
				return err
			}
			params.UserID = &userID
		}
		row, err := queries.InsertRequest(ctx, params)
		if err != nil {
			return err
		}
		if len(seasons) > 0 {
			if err := queries.InsertRequestSeasons(ctx, sqlc.InsertRequestSeasonsParams{RequestID: row.ID, Seasons: seasons}); err != nil {
				return err
			}
		}
		item = storedItem(row, seasons)
		item.Title = poster
		return nil
	})
	if err == nil && approved && r.onApproved != nil {
		r.onApproved(key.Kind, libraryID, slices.Clone(seasons))
	}
	return item, err
}

func (r *Requests) checkRequest(ctx context.Context, key TitleKey, seasons []int32) (Poster, error) {
	stored, err := r.catalogTitle(ctx, key)
	if err != nil {
		return Poster{}, err
	}
	if key.Kind == library.MediaMovie {
		waiting, err := r.queries.PendingTitles(ctx, sqlc.PendingTitlesParams{Kind: sqlc.MediaKindMovie, TmdbIds: []int32{key.TMDBID}})
		if err != nil {
			return Poster{}, err
		}
		if stored.ID != 0 || len(waiting) != 0 {
			return Poster{}, fmt.Errorf("%w: movie %d is in the library or already requested", library.ErrAlreadyExists, key.TMDBID)
		}
	} else {
		pending, err := r.pendingSeasons(ctx, key)
		if err != nil {
			return Poster{}, err
		}
		for _, number := range seasons {
			if slices.Contains(pending, number) {
				return Poster{}, fmt.Errorf("%w: season %d is already requested", library.ErrAlreadyExists, number)
			}
		}
	}

	var poster Poster
	var summaries []library.SeasonSummary
	if stored.ID != 0 {
		poster = catalogPoster(key, stored)
		summaries, err = r.catalog.CatalogSeasonSummaries(ctx, stored.ID)
	} else {
		var tvdbID int
		languages, language, langErr := r.foreignLanguage(ctx)
		if langErr != nil {
			return Poster{}, langErr
		}
		poster, tvdbID, err = r.readReference(ctx, key, language)
		if err == nil && key.Kind == library.MediaSeries {
			summaries, err = r.providerSeasons(ctx, tvdbID, languages.Foreign)
		}
	}
	if err != nil || key.Kind == library.MediaMovie {
		return poster, err
	}
	for _, number := range seasons {
		index := slices.IndexFunc(summaries, func(season library.SeasonSummary) bool { return season.Number == number })
		if index == -1 {
			return Poster{}, fmt.Errorf("%w: season %d", library.ErrNotFound, number)
		}
		if summaries[index].Selected {
			return Poster{}, fmt.Errorf("%w: season %d is selected", library.ErrAlreadyExists, number)
		}
	}
	return poster, nil
}

func (r *Requests) add(ctx context.Context, key TitleKey, seasons []int32, placement Placement) (int32, error) {
	if placement.RootFolderID == 0 || placement.QualityProfileID == 0 {
		defaults, err := r.placementDefaults(ctx, key.Kind)
		if err != nil {
			return 0, err
		}
		placement.RootFolderID = cmp.Or(placement.RootFolderID, defaults.RootFolderID)
		placement.QualityProfileID = cmp.Or(placement.QualityProfileID, defaults.QualityProfileID)
	}
	numbers := make([]int, 0, len(seasons))
	for _, number := range seasons {
		numbers = append(numbers, int(number))
	}
	return r.adder.Add(ctx, library.AddRequest{Kind: key.Kind, TMDBID: int(key.TMDBID), RootFolderID: placement.RootFolderID, QualityProfileID: placement.QualityProfileID, Seasons: numbers})
}

// Approve adds a pending request's title and seasons before recording the decision.
func (r *Requests) Approve(ctx context.Context, id int32, login string, placement Placement) error {
	return r.withPending(ctx, id, nil, func(row sqlc.GetRequestRow) error {
		key := requestKey(row.MediaRequest)
		libraryID, err := r.add(ctx, key, row.Seasons, placement)
		if err != nil {
			return err
		}
		if err := r.decide(context.WithoutCancel(ctx), id, sqlc.RequestStatusApproved, login); err != nil {
			return err
		}
		if r.onApproved != nil {
			r.onApproved(key.Kind, libraryID, row.Seasons)
		}
		return nil
	})
}

// Decline declines a pending request, freeing the title or seasons for later requests.
func (r *Requests) Decline(ctx context.Context, id int32, login string) error {
	return r.withPending(ctx, id, nil, func(sqlc.GetRequestRow) error {
		return r.decide(ctx, id, sqlc.RequestStatusDeclined, login)
	})
}

// Withdraw deletes a pending request belonging to the caller.
func (r *Requests) Withdraw(ctx context.Context, id int32, caller Caller) error {
	return r.withPending(ctx, id, &caller, func(sqlc.GetRequestRow) error {
		changed, err := r.queries.DeleteRequest(ctx, id)
		return r.checkPendingWrite(ctx, id, changed, err)
	})
}

func (r *Requests) withPending(ctx context.Context, id int32, caller *Caller, act func(sqlc.GetRequestRow) error) error {
	initial, err := r.queries.GetRequest(ctx, id)
	if err != nil {
		return requestError(id, err)
	}
	unlock, err := r.locks.acquire(ctx, requestKey(initial.MediaRequest))
	if err != nil {
		return err
	}
	defer unlock()

	row, err := r.queries.GetRequest(ctx, id)
	if err != nil {
		return requestError(id, err)
	}
	if caller != nil {
		email, login := caller.identity()
		if email != nil && (row.MediaRequest.UserID == nil || row.Email != *email) ||
			login != nil && (row.MediaRequest.RequestedBy == nil || *row.MediaRequest.RequestedBy != *login) {
			return requestError(id, pgx.ErrNoRows)
		}
	}
	if row.MediaRequest.Status != sqlc.RequestStatusPending {
		return notPending(id)
	}
	return act(row)
}

func (r *Requests) decide(ctx context.Context, id int32, status sqlc.RequestStatus, login string) error {
	changed, err := r.queries.DecideRequest(ctx, sqlc.DecideRequestParams{ID: id, Status: status, Login: &login})
	return r.checkPendingWrite(ctx, id, changed, err)
}

func (r *Requests) checkPendingWrite(ctx context.Context, id int32, changed int64, err error) error {
	if err != nil || changed != 0 {
		return err
	}
	if _, err := r.queries.GetRequest(ctx, id); err != nil {
		return requestError(id, err)
	}
	return notPending(id)
}

func notPending(id int32) error {
	return fmt.Errorf("%w: request %d is not pending", library.ErrFailedPrecondition, id)
}
