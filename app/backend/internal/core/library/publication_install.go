package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// PublicationBackup retires a root-relative file only if its full expected identity matches.
type PublicationBackup struct {
	Path     string
	Identity FileIdentity
}

// PublicationInstall maps a direct scratch filename to its root-relative catalog path.
type PublicationInstall struct{ Stage, Path string }

// PublicationPlan comes from the publisher's locked recheck. It must exclude old
// files still needed by other episodes when replacing (rather than rewriting) a release.
type PublicationPlan struct {
	Backups  []PublicationBackup
	Installs []PublicationInstall
}

// Finish installs a whole release after recheck. The catalog callback writes metadata
// and (for imports only) credit with tx; it must not commit or roll back tx itself.
// On return this operation is consumed, including on error. Failures that cannot
// be safely rolled back keep their durable journal and block the title.
func (p *Publication) Finish(ctx context.Context, recheck func() (PublicationPlan, error), catalog func(pgx.Tx) error) error {
	return p.finish(ctx, recheck, catalog, nativeDisk(), pgx.Tx.Commit)
}

func (p *Publication) finish(ctx context.Context, recheck func() (PublicationPlan, error), catalog func(pgx.Tx) error, disk publicationDisk, commit func(pgx.Tx, context.Context) error) error {
	catalogue := p.library
	catalogue.mu.Lock()
	committed := false
	defer func() {
		catalogue.mu.Unlock()
		if committed && catalogue.published != nil {
			catalogue.published()
		}
	}()
	if p.stage == nil {
		return fmt.Errorf("%w: publication no longer staging", ErrFailedPrecondition)
	}
	defer p.closeStage()
	// The stage handle stays valid for a recheck that needs to stat a prepared file.
	err := p.prepareAndInstall(ctx, recheck, disk)
	if err == nil {
		err = p.commitCatalog(ctx, catalog, commit)
		committed = err == nil
	}
	phase, recoveryErr := p.settle(context.WithoutCancel(ctx), disk)
	if phase == "committed" {
		// The journal can confirm the commit even if its acknowledgement was lost.
		committed = true
		return recoveryErr
	}
	return errors.Join(err, recoveryErr)
}

func (p *Publication) prepareAndInstall(ctx context.Context, recheck func() (PublicationPlan, error), disk publicationDisk) error {
	// Do not pin a pool connection while the publisher reads its own preconditions.
	// Check the registration and ignore only our own staging reservation.
	raw, err := p.library.store.queries.ReadPublicationReservation(ctx, sqlc.ReadPublicationReservationParams{
		PublicationID: p.id, RootFolderID: p.registered.ID, RootPath: p.registered.Path, MediaKind: sqlc.MediaKind(p.registered.Kind),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: publication reservation changed", ErrFailedPrecondition)
	}
	if err != nil {
		return err
	}
	var manifest publicationManifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		return err
	}
	if err := p.validate(manifest); err != nil {
		return err
	}
	root, err := openPublicationRoot(p.registered, manifest)
	if err != nil {
		return err
	}
	defer root.Close()
	plan, err := recheck()
	if err != nil {
		return err
	}
	if err = p.prepareFiles(root, plan, &manifest, disk); err != nil {
		return err
	}
	if err = pgx.BeginFunc(ctx, p.library.store.pool, func(transaction pgx.Tx) error {
		return setPublicationPhase(ctx, p.library.store.queries.WithTx(transaction), p.id, "prepared", manifest)
	}); err != nil {
		return err
	}
	return p.install(ctx, root, &manifest, disk)
}

func (p *Publication) prepareFiles(root *os.Root, plan PublicationPlan, manifest *publicationManifest, disk publicationDisk) error {
	work := publicationDir(p.id)
	for i, backup := range plan.Backups {
		manifest.Backups = append(manifest.Backups, publicationRename{backup.Path, filepath.Join(work, fmt.Sprintf("backup-%d", i)), backup.Identity})
	}
	for _, item := range plan.Installs {
		if !directName(item.Stage) {
			return fmt.Errorf("invalid scratch filename %q", item.Stage)
		}
		manifest.Installs = append(manifest.Installs, publicationRename{From: filepath.Join(work, "stage", item.Stage), To: item.Path})
	}
	if err := p.validate(*manifest); err != nil {
		return err
	}
	if len(manifest.Installs) == 0 {
		if len(manifest.Backups) == 0 {
			return errors.New("empty publication")
		}
		// A deletion has no staged install to sync the new work directory's ancestors.
		if err := disk.syncParents(root, manifest.Backups[0].To); err != nil {
			return err
		}
	}
	for _, backup := range manifest.Backups {
		got, err := inspectPublicationFile(root, backup.From, nil)
		if err != nil || got != backup.Identity {
			return fmt.Errorf("backup source %q changed: %w", backup.From, errors.Join(ErrFailedPrecondition, err))
		}
	}
	for i, item := range manifest.Installs {
		id, err := inspectPublicationFile(root, item.From, disk.sync)
		if err != nil {
			return err
		}
		manifest.Installs[i].Identity = id
		if err := ensurePublicationParent(root, manifest.TitleDir, item.To); err != nil {
			return err
		}
		if err := errors.Join(disk.syncParents(root, item.From), disk.syncParents(root, item.To)); err != nil {
			return err
		}
	}
	return nil
}

func ensurePublicationParent(root *os.Root, title, path string) error {
	dir, err := openScanDir(root, title)
	if err != nil {
		return err
	}
	defer dir.Close()
	parent := filepath.Dir(path)
	if parent != title {
		err = dir.Mkdir(filepath.Base(parent), 0o755)
		if errors.Is(err, fs.ErrExist) {
			err = nil
		}
	}
	return err
}

func (p *Publication) validate(manifest publicationManifest) error {
	work := publicationDir(p.id)
	if !directName(manifest.TitleDir) || ignoredScanName(manifest.TitleDir) || len(manifest.WorkDirs) != 1 || manifest.WorkDirs[0] != work {
		return errors.New("invalid publication directories")
	}
	inventory := func(path string) bool {
		parts := strings.Split(path, "/")
		if filepath.Clean(path) != path || len(parts) < 2 || parts[0] != manifest.TitleDir {
			return false
		}
		name := parts[len(parts)-1]
		if !directName(name) || ignoredScanName(name) {
			return false
		}
		return len(parts) == 2 || len(parts) == 3 && p.registered.Kind == MediaSeries && directName(parts[1]) && !ignoredScanName(parts[1]) && !plexExtras(parts[1])
	}
	sources, targets := map[string]bool{}, map[string]bool{}
	valid := func(step publicationRename) bool {
		if sources[step.From] || targets[step.To] {
			return false
		}
		sources[step.From] = true
		targets[step.To] = true
		return true
	}
	for i, backup := range manifest.Backups {
		if !inventory(backup.From) || backup.To != filepath.Join(work, fmt.Sprintf("backup-%d", i)) || !valid(backup) {
			return fmt.Errorf("invalid publication backup %+v", backup)
		}
	}
	for _, step := range manifest.Installs {
		if filepath.Dir(step.From) != filepath.Join(work, "stage") || filepath.Clean(step.From) != step.From || !directName(filepath.Base(step.From)) || !inventory(step.To) || !valid(step) {
			return fmt.Errorf("invalid publication install %+v", step)
		}
	}
	return nil
}

func (p *Publication) install(ctx context.Context, root *os.Root, manifest *publicationManifest, disk publicationDisk) error {
	for group, steps := range [][]publicationRename{manifest.Backups, manifest.Installs} {
		for i, step := range steps {
			if err := ctx.Err(); err != nil {
				return err
			}
			actual, err := disk.move(root, step)
			if err != nil {
				if group == 0 && actual != (FileIdentity{}) && actual != step.Identity {
					// Only a destination in our private backup directory proves we moved
					// the racing replacement. A changed public install is never ours to undo.
					steps[i].Identity = actual
					ctx := context.WithoutCancel(ctx)
					err = errors.Join(err, pgx.BeginFunc(ctx, p.library.store.pool, func(transaction pgx.Tx) error {
						return setPublicationPhase(ctx, p.library.store.queries.WithTx(transaction), p.id, "prepared", *manifest)
					}))
				}
				return err
			}
		}
	}
	return nil
}

func (p *Publication) commitCatalog(ctx context.Context, catalog func(pgx.Tx) error, commit func(pgx.Tx, context.Context) error) error {
	transaction, err := p.library.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = transaction.Rollback(context.WithoutCancel(ctx)) }() // no-op after Commit
	if err = catalog(transaction); err != nil {
		return err
	}
	count, err := p.library.store.queries.WithTx(transaction).CommitPublication(ctx, p.id)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("publication no longer prepared")
	}
	return commit(transaction, ctx)
}

// settle always starts from a fresh locked read. After durable rollback, switch
// to staging BEFORE deleting any restored stage, so a crash halfway through
// cleanup never makes an expected rename identity disappear from both ends.
func (p *Publication) settle(ctx context.Context, disk publicationDisk) (string, error) {
	var phase string
	err := pgx.BeginFunc(ctx, p.library.store.pool, func(transaction pgx.Tx) error {
		var manifest publicationManifest
		var err error
		queries := p.library.store.queries.WithTx(transaction)
		phase, manifest, err = lockPublication(ctx, queries, p.id)
		if err != nil {
			return err
		}
		if err = p.validate(manifest); err != nil {
			return err
		}
		root, err := openPublicationRoot(p.registered, manifest)
		if err != nil {
			return err
		}
		defer root.Close()
		switch phase {
		case "prepared":
			for _, steps := range [][]publicationRename{manifest.Installs, manifest.Backups} {
				for i := len(steps) - 1; i >= 0; i-- {
					if err := disk.undo(root, steps[i]); err != nil {
						return &publicationConflict{manifest.TitleDir, err}
					}
				}
			}
			manifest.Backups = nil
			manifest.Installs = nil
			return setPublicationPhase(ctx, queries, p.id, "staging", manifest)
		case "committed":
			for _, step := range manifest.Installs {
				got, err := inspectPublicationFile(root, step.To, nil)
				if err != nil || got != step.Identity {
					return &publicationConflict{manifest.TitleDir, fmt.Errorf("committed destination %q changed: %w", step.To, errors.Join(ErrFailedPrecondition, err))}
				}
			}
		case "staging":
		default:
			return fmt.Errorf("unexpected publication phase %s", phase)
		}
		if err := removeWork(root, p.id, manifest, phase == "committed"); err != nil {
			return &publicationConflict{manifest.TitleDir, err}
		}
		return queries.DeletePublication(ctx, p.id)
	})
	if err == nil && phase == "prepared" {
		err = p.discard(ctx)
	}
	return phase, err
}
