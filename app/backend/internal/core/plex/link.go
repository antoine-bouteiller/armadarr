package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	pms "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

// Errors mapped to the Plex settings RPC status codes.
var (
	ErrNotFound           = errors.New("plex: not found")
	ErrFailedPrecondition = errors.New("plex: precondition failed")
	ErrInvalidArgument    = errors.New("plex: invalid argument")
	ErrUnavailable        = errors.New("plex: unavailable")
)

// Link is the credential-free view of the saved account and selection.
type Link struct {
	AccountLinked bool
	ServerName    string
	UserTitle     string
	LinkedAt      time.Time
}

// Attempt identifies a pending sign-in without disclosing its result.
type Attempt struct {
	AuthURL   string
	PINID     int64
	ExpiresAt time.Time
}

// Targets lists the owned servers and Home users available to the account.
type Targets struct {
	Servers        []Server
	Users          []User
	SelectedServer string
	SelectedUser   string
}

// Server identifies an owned Plex Media Server.
type Server struct {
	MachineIdentifier string
	Name              string
}

// User describes a member of the linked Plex Home.
type User struct {
	UUID      string
	Title     string
	Owner     bool
	Protected bool
}

type pendingAttempt struct {
	pinID            int64
	clientIdentifier string
	expiresAt        time.Time
}

// Get returns the current link without contacting Plex.
func (d *Domain) Get(ctx context.Context) (Link, error) {
	cfg, err := d.store.load(ctx)
	if err != nil {
		return Link{}, err
	}
	return linkView(cfg), nil
}

// Start replaces the pending sign-in with a new strong PIN.
func (d *Domain) Start(ctx context.Context) (Attempt, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	cfg, err := d.store.load(ctx)
	if err != nil {
		return Attempt{}, err
	}
	clientID := cfg.ClientIdentifier
	if clientID == "" {
		clientID = uuid.NewString()
	}
	pin, err := d.account.CreatePIN(ctx, clientID)
	if err != nil {
		return Attempt{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if pin.ID <= 0 || pin.Code == "" || pin.ExpiresAt.IsZero() {
		return Attempt{}, fmt.Errorf("%w: incomplete sign-in PIN", ErrUnavailable)
	}
	d.pending = &pendingAttempt{pinID: pin.ID, clientIdentifier: clientID, expiresAt: pin.ExpiresAt}
	return Attempt{AuthURL: pms.AuthURL(clientID, pin.Code), PINID: pin.ID, ExpiresAt: pin.ExpiresAt}, nil
}

// Check consumes an approved or expired attempt.
func (d *Domain) Check(ctx context.Context, pinID int64) (Link, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	attempt := d.pending
	if attempt == nil || attempt.pinID != pinID {
		return Link{}, false, ErrNotFound
	}
	var pin pms.PIN
	var err error
	checkedAt := d.now()
	if checkedAt.Before(attempt.expiresAt) {
		pin, err = d.account.CheckPIN(ctx, attempt.clientIdentifier, pinID)
		checkedAt = d.now()
	}
	if !checkedAt.Before(attempt.expiresAt) {
		d.pending = nil
		return Link{}, false, fmt.Errorf("%w: sign-in PIN expired", ErrFailedPrecondition)
	}
	if err != nil {
		return Link{}, false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if pin.AuthToken == "" {
		return Link{}, false, nil
	}

	cfg, err := d.store.load(ctx)
	if err != nil {
		return Link{}, false, err
	}
	cfg.ClientIdentifier = attempt.clientIdentifier
	cfg.AccountToken = pin.AuthToken
	cfg.LinkedAt = checkedAt.UTC()
	if err := d.store.save(ctx, cfg); err != nil {
		return Link{}, false, err
	}
	d.pending = nil
	return linkView(cfg), true, nil
}

// Targets lists owned servers and Home users, owner first.
func (d *Domain) Targets(ctx context.Context) (Targets, error) {
	cfg, err := d.store.load(ctx)
	if err != nil {
		return Targets{}, err
	}
	servers, users, err := d.accountTargets(ctx, cfg)
	if err != nil {
		return Targets{}, err
	}

	var targets Targets
	if cfg.Server != nil {
		targets.SelectedServer = cfg.Server.MachineIdentifier
	}
	if cfg.User != nil {
		targets.SelectedUser = cfg.User.UUID
	}
	for _, server := range servers {
		targets.Servers = append(targets.Servers, Server{MachineIdentifier: server.ClientIdentifier, Name: server.Name})
	}
	for _, owner := range []bool{true, false} {
		for _, user := range users {
			if user.Admin == owner {
				targets.Users = append(targets.Users, User{UUID: user.UUID, Title: user.Title, Owner: user.Admin, Protected: user.Protected})
			}
		}
	}
	return targets, nil
}

// Select checks the credentials and server identity before saving either target.
func (d *Domain) Select(ctx context.Context, machineID, userUUID, pin string) (Link, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if machineID == "" || userUUID == "" {
		return Link{}, fmt.Errorf("%w: select a Plex server and Home user", ErrInvalidArgument)
	}
	cfg, err := d.store.load(ctx)
	if err != nil {
		return Link{}, err
	}
	servers, users, err := d.accountTargets(ctx, cfg)
	if err != nil {
		return Link{}, err
	}
	serverIndex := slices.IndexFunc(servers, func(server pms.Resource) bool { return server.ClientIdentifier == machineID })
	if serverIndex < 0 {
		return Link{}, fmt.Errorf("%w: account does not own that Plex server", ErrInvalidArgument)
	}
	userIndex := slices.IndexFunc(users, func(user pms.HomeUser) bool { return user.UUID == userUUID })
	if userIndex < 0 {
		return Link{}, fmt.Errorf("%w: unknown Plex Home user", ErrInvalidArgument)
	}
	server, user := servers[serverIndex], users[userIndex]
	if server.AccessToken == "" {
		return Link{}, fmt.Errorf("%w: owned server has no access token", ErrUnavailable)
	}

	var userToken string
	if !user.Admin {
		userToken, err = d.serverTokenForUser(ctx, cfg, server.ClientIdentifier, user.UUID, pin)
		if err != nil {
			return Link{}, err
		}
	}
	serverURL, err := d.reachableConnection(ctx, cfg.ClientIdentifier, server)
	if err != nil {
		return Link{}, err
	}
	cfg.Server = &serverConfig{MachineIdentifier: server.ClientIdentifier, Name: server.Name, URL: serverURL, Token: server.AccessToken}
	cfg.User = &userConfig{UUID: user.UUID, Title: user.Title, Token: userToken}
	if err := d.store.save(ctx, cfg); err != nil {
		return Link{}, err
	}
	return linkView(cfg), nil
}

// Unlink clears the account, selection and pending sign-in.
func (d *Domain) Unlink(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if err := d.store.save(ctx, config{}); err != nil {
		return err
	}
	d.pending = nil
	return nil
}

func linkView(cfg config) Link {
	link := Link{AccountLinked: cfg.AccountToken != "", LinkedAt: cfg.LinkedAt}
	if cfg.Server != nil {
		link.ServerName = cfg.Server.Name
	}
	if cfg.User != nil {
		link.UserTitle = cfg.User.Title
	}
	return link
}

func (d *Domain) accountTargets(ctx context.Context, cfg config) ([]pms.Resource, []pms.HomeUser, error) {
	if cfg.AccountToken == "" {
		return nil, nil, fmt.Errorf("%w: link a Plex account first", ErrFailedPrecondition)
	}
	resources, err := d.account.ListResources(ctx, cfg.ClientIdentifier, cfg.AccountToken)
	if err != nil {
		return nil, nil, accountTargetsError(err)
	}
	users, err := d.account.ListHomeUsers(ctx, cfg.ClientIdentifier, cfg.AccountToken)
	if err != nil {
		return nil, nil, accountTargetsError(err)
	}
	servers := slices.DeleteFunc(resources, func(resource pms.Resource) bool {
		return !resource.Owned || !isServer(resource)
	})
	return servers, users, nil
}

func isServer(resource pms.Resource) bool {
	for capability := range strings.SplitSeq(resource.Provides, ",") {
		if strings.TrimSpace(capability) == "server" {
			return resource.ClientIdentifier != ""
		}
	}
	return false
}

func accountTargetsError(err error) error {
	switch statusCode(err) {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: Plex refused the account token", ErrFailedPrecondition)
	default:
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
}

func statusCode(err error) int {
	var status *pms.HTTPError
	if errors.As(err, &status) {
		return status.StatusCode
	}
	return 0
}

func (d *Domain) serverTokenForUser(ctx context.Context, cfg config, machineID, userUUID, pin string) (string, error) {
	token, err := d.account.SwitchUser(ctx, cfg.ClientIdentifier, cfg.AccountToken, userUUID, pin)
	if err != nil {
		switch statusCode(err) {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
			return "", fmt.Errorf("%w: Plex refused the Home user PIN", ErrInvalidArgument)
		case http.StatusNotFound:
			return "", fmt.Errorf("%w: unknown Plex Home user", ErrInvalidArgument)
		default:
			return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
	}
	resources, err := d.account.ListResources(ctx, cfg.ClientIdentifier, token)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	for _, resource := range resources {
		if resource.ClientIdentifier == machineID && resource.AccessToken != "" && isServer(resource) {
			return resource.AccessToken, nil
		}
	}
	return "", fmt.Errorf("%w: Plex Home user has no access to the selected server", ErrFailedPrecondition)
}

func (d *Domain) reachableConnection(ctx context.Context, clientID string, server pms.Resource) (string, error) {
	for _, local := range []bool{true, false} {
		for _, conn := range server.Connections {
			if conn.Relay || conn.Local != local {
				continue
			}
			identity, err := pms.New(conn.URI, d.httpClient).Identity(ctx, clientID)
			if err == nil && identity.MachineIdentifier == server.ClientIdentifier {
				return conn.URI, nil
			}
			if err := ctx.Err(); err != nil {
				return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
			}
		}
	}
	return "", fmt.Errorf("%w: no connection matched the selected server", ErrUnavailable)
}
