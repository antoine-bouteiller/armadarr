package plex

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pms "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

type item sqlc.ListItemsRow

type run struct {
	config
	store     *Store
	client    *pms.Client
	clock     func() time.Time
	now       time.Time
	languages library.Languages
	sections  []pms.Section
	listings  map[string]listing
	parts     map[int32]sqlc.ListPartsRow
}

type listing struct {
	keys map[string]string
	err  error
}

func (d *Domain) sync(ctx context.Context, catalog *library.Library) error {
	return d.run(ctx, catalog, false)
}

func (d *Domain) verify(ctx context.Context, catalog *library.Library) error {
	return d.run(ctx, catalog, true)
}

func (d *Domain) run(ctx context.Context, catalog *library.Library, verify bool) error {
	cfg, err := d.store.load(ctx)
	if err != nil || cfg.Server == nil {
		return err
	}
	languages, err := catalog.Languages(ctx)
	if err != nil {
		return err
	}
	titles, err := catalog.ListTitleFiles(ctx)
	if err != nil {
		return err
	}
	rows, err := sqlc.New(d.store.pool).ListItems(ctx)
	if err != nil {
		return err
	}
	items := make(map[string]item, len(rows))
	for _, row := range rows {
		items[item(row).scope()] = item(row)
	}
	job := run{
		config: cfg, store: d.store, client: pms.New(cfg.Server.URL, d.httpClient),
		clock: d.now, languages: languages, listings: make(map[string]listing),
	}
	if verify {
		err = job.verifyItems(ctx, titles, items)
	} else {
		err = job.syncItems(ctx, titles, items)
	}
	if errors.Is(err, errSelectionChanged) {
		return nil
	}
	return err
}

func (r *run) syncItems(ctx context.Context, titles []library.TitleFiles, items map[string]item) error {
	parts, err := sqlc.New(r.store.pool).ListParts(ctx)
	if err != nil {
		return err
	}
	r.parts = make(map[int32]sqlc.ListPartsRow, len(parts))
	for _, part := range parts {
		r.parts[part.MediaFileID] = part
	}
	active := make(map[string]bool)
	for _, title := range titles {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(title.Files) == 0 {
			continue
		}
		scope := fmt.Sprintf("%s/%d", title.Kind, title.ID)
		active[scope] = true
		for _, file := range title.Files {
			active[fileScope(file.ID)] = true
		}
		r.now = r.clock().Truncate(time.Microsecond)
		if err := r.syncTitle(ctx, title, items[scope]); err != nil && !retired(err) {
			return err
		}
	}
	return r.cleanup(ctx, active)
}

// A publication or removal can retire a file or title while Plex is responding.
func retired(err error) bool {
	var pgerr *pgconn.PgError
	return errors.As(err, &pgerr) && pgerr.Code == "23503" && (pgerr.TableName == "plex_items" || pgerr.TableName == "plex_parts")
}

func (r *run) verifyItems(ctx context.Context, titles []library.TitleFiles, items map[string]item) error {
	var firstReadError error
	for _, title := range titles {
		if err := ctx.Err(); err != nil {
			return err
		}
		row := items[fmt.Sprintf("%s/%d", title.Kind, title.ID)]
		if row.RatingKey == "" {
			continue
		}
		if err := r.loadSections(ctx); err != nil {
			return err
		}
		found, err := r.client.ReadItem(ctx, r.ClientIdentifier, r.Server.Token, row.RatingKey)
		if err != nil && statusCode(err) != 404 {
			if firstReadError == nil {
				firstReadError = err
			}
			continue
		}
		_, want := r.override(title)
		if err == nil && found.LanguageOverride() == want {
			continue
		}
		row.CheckedAt = nil
		if err := r.saveItem(ctx, row, nil, false, nil); err != nil && !retired(err) {
			return err
		}
	}
	return firstReadError
}

func (i item) scope() string {
	if i.MovieID != 0 {
		return fmt.Sprintf("movie/%d", i.MovieID)
	}
	return fmt.Sprintf("series/%d", i.SeriesID)
}
func fileScope(id int32) string { return fmt.Sprintf("file/%d", id) }

func (r *run) cleanup(ctx context.Context, active map[string]bool) error {
	issues, err := tasks.NewStore(r.store.pool).ListIssues(ctx, true)
	if err != nil {
		return err
	}
	for _, issue := range issues {
		if issue.Source != "plex.sync" || issue.Scope == "run" || active[issue.Scope] {
			continue
		}
		if err := r.reconcile(ctx, issue.Scope, nil); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) reconcile(ctx context.Context, scope string, issues []tasks.Issue) error {
	return r.store.apply(ctx, r.config, func(transaction pgx.Tx) error { return r.store.issues.ReconcileIn(ctx, transaction, scope, issues) })
}

func (r *run) syncTitle(ctx context.Context, title library.TitleFiles, row item) error {
	if r.now.Sub(row.ScannedAt) < time.Minute {
		return nil
	}
	moved := row.Path != title.Path
	scan := moved || row.RatingKey == "" && row.CheckedAt != nil && !row.CheckedAt.Before(row.ScannedAt) && r.now.Sub(*row.CheckedAt) > time.Hour
	var latest time.Time
	var drop []int32
	var pending []library.TitleFile
	native, _ := r.override(title)
	for _, file := range title.Files {
		if file.AddedAt.After(latest) {
			latest = file.AddedAt
		}
		scan = scan || file.AddedAt.After(row.ScannedAt) || file.SidecarAddedAt.After(row.ScannedAt)
		part, exists := r.parts[file.ID]
		if exists && (moved || part.Path != file.Path || part.SizeBytes != file.SizeBytes || !part.ModifiedAt.Equal(file.ModifiedAt)) {
			scan = true
			drop = append(drop, file.ID)
		}
		retry := part.PartID == "" && r.now.Sub(part.CheckedAt) > time.Hour
		if retry && part.CheckedAt.After(row.ScannedAt) {
			scan = true
		}
		changed := part.PartID != "" && (part.AudioLanguage != title.OriginalLanguage || part.NativeLanguage != native)
		if !exists || retry || changed || file.SidecarAddedAt.After(part.CheckedAt) {
			pending = append(pending, file)
		}
	}
	lookup := row.CheckedAt == nil || row.CheckedAt.Before(row.ScannedAt) || row.RefreshPending || row.RatingKey != "" && row.LanguageOverride != native
	if !scan && !lookup && (row.RatingKey == "" || len(pending) == 0) {
		return nil
	}
	if err := r.loadSections(ctx); err != nil {
		return err
	}
	section := covering(r.sections, title)
	if section.Refreshing {
		return nil
	}
	if row.Path != title.Path {
		row = item{Path: title.Path}
		if title.Kind == library.MediaMovie {
			row.MovieID = title.ID
		} else {
			row.SeriesID = title.ID
		}
	}
	if section.Key == "" {
		row.ScannedAt = r.now
		row.CheckedAt = &r.now
		row.RatingKey = ""
		row.LanguageOverride = ""
		row.RefreshPending = false
		return r.saveItem(ctx, row, fileIDs(title), true, missing("plex", filepath.Dir(title.Path)))
	}
	if scan {
		if err := r.client.ScanFolder(ctx, r.ClientIdentifier, r.Server.Token, section.Key, title.Path); err != nil {
			return r.reconcile(ctx, row.scope(), failed("plex", err))
		}
		row.ScannedAt = r.clock()
		return r.saveItem(ctx, row, drop, false, nil)
	}
	var found pms.Item
	if lookup {
		var err error
		found, err = r.lookup(ctx, title, section.Key, row.RatingKey)
		if err != nil {
			return r.reconcile(ctx, row.scope(), failed("plex", err))
		}
		if found.RatingKey != row.RatingKey {
			drop = fileIDs(title)
			pending = title.Files
			row.RefreshPending = false
		}
		row.RatingKey = found.RatingKey
		if row.RatingKey == "" {
			row.CheckedAt = &r.now
			row.LanguageOverride = ""
			var issues []tasks.Issue
			if r.now.Sub(latest) > 24*time.Hour {
				issues = missing("plex", title.Path)
			}
			return r.saveItem(ctx, row, drop, true, issues)
		}
		row.LanguageOverride = native
		_, want := r.override(title)
		if found.LanguageOverride() != want {
			if err := r.client.SetLanguageOverride(ctx, r.ClientIdentifier, r.Server.Token, row.RatingKey, want); err != nil {
				return r.reconcile(ctx, row.scope(), failed("plex", err))
			}
			row.RefreshPending = true
			if err := r.saveItem(ctx, row, drop, false, nil); err != nil {
				return err
			}
			drop = nil
		}
		if row.RefreshPending {
			if err := r.client.RefreshItem(ctx, r.ClientIdentifier, r.Server.Token, row.RatingKey); err != nil {
				return r.reconcile(ctx, row.scope(), failed("plex", err))
			}
		}
		row.CheckedAt = &r.now
		row.RefreshPending = false
		if err := r.saveItem(ctx, row, drop, true, nil); err != nil {
			return err
		}
	}
	if len(pending) == 0 {
		return nil
	}
	return r.streams(ctx, title, row, found, pending)
}

func covering(sections []pms.Section, title library.TitleFiles) pms.Section {
	kind := "movie"
	if title.Kind == library.MediaSeries {
		kind = "show"
	}
	for _, section := range sections {
		if section.Type != kind {
			continue
		}
		for _, loc := range section.Locations {
			if loc.Path != "" && strings.HasPrefix(title.Path, strings.TrimRight(loc.Path, "/")+"/") {
				return section
			}
		}
	}
	return pms.Section{}
}

func (r *run) find(ctx context.Context, title library.TitleFiles, section string) (string, error) {
	list, ok := r.listings[section]
	if !ok {
		list.keys = make(map[string]string)
		list.err = r.client.ListItems(ctx, r.ClientIdentifier, r.Server.Token, section, func(i pms.Item) error {
			for _, guid := range i.GUIDs {
				if strings.HasPrefix(guid.ID, "tmdb://") || strings.HasPrefix(guid.ID, "tvdb://") {
					list.keys[guid.ID] = i.RatingKey
				}
			}
			return nil
		})
		r.listings[section] = list
	}
	guid := fmt.Sprintf("tmdb://%d", title.TMDBID)
	if title.Kind == library.MediaSeries {
		guid = fmt.Sprintf("tvdb://%d", title.TVDBID)
	}
	return list.keys[guid], list.err
}

func failed(subject string, err error) []tasks.Issue {
	return []tasks.Issue{{Subject: subject, Reason: "plex_write_failed", Params: map[string]string{"error": err.Error()}}}
}

func missing(subject, path string) []tasks.Issue {
	return []tasks.Issue{{Subject: subject, Reason: "plex_item_missing", Params: map[string]string{"path": path}}}
}

func (r *run) saveItem(ctx context.Context, row item, drop []int32, reconcile bool, issues []tasks.Issue) error {
	return r.store.apply(ctx, r.config, func(transaction pgx.Tx) error {
		q := sqlc.New(transaction)
		if err := q.SaveItem(ctx, sqlc.SaveItemParams(row)); err != nil {
			return err
		}
		if len(drop) > 0 {
			if err := q.DeleteParts(ctx, drop); err != nil {
				return err
			}
		}
		if reconcile {
			return r.store.issues.ReconcileIn(ctx, transaction, row.scope(), issues)
		}
		return nil
	})
}

func fileIDs(title library.TitleFiles) []int32 {
	ids := make([]int32, len(title.Files))
	for i, f := range title.Files {
		ids[i] = f.ID
	}
	return ids
}

func (r *run) loadSections(ctx context.Context) error {
	if r.sections != nil {
		return nil
	}
	sections, err := r.client.ListSections(ctx, r.ClientIdentifier, r.Server.Token)
	if err != nil {
		if stale := r.store.apply(ctx, r.config, func(pgx.Tx) error { return nil }); stale != nil {
			return stale
		}
		return &tasks.Failure{Subject: "plex", Reason: "plex_unreachable", Message: err.Error(), Params: map[string]string{"error": err.Error()}}
	}
	r.sections = append([]pms.Section{}, sections...)
	return nil
}

func (r *run) override(title library.TitleFiles) (string, string) {
	if title.OriginalLanguage == r.languages.Native {
		return r.languages.Native, r.languages.NativeTMDB()
	}
	return "", ""
}

func (r *run) lookup(ctx context.Context, title library.TitleFiles, section, key string) (pms.Item, error) {
	if key != "" {
		current, err := r.client.ReadItem(ctx, r.ClientIdentifier, r.Server.Token, key)
		if statusCode(err) != 404 {
			return current, err
		}
	}
	key, err := r.find(ctx, title, section)
	if err != nil || key == "" {
		return pms.Item{}, err
	}
	return r.client.ReadItem(ctx, r.ClientIdentifier, r.Server.Token, key)
}
