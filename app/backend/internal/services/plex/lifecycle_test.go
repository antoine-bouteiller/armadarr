package plex_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

var tokens = []string{accountToken, relinkedToken, switchedToken, serverToken, otherServerToken, sharedToken, userToken}

func plexCall[Request, Response proto.Message](t *testing.T, rpc func(context.Context, Request) (Response, error), req Request) Response {
	t.Helper()
	res, err := rpc(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := proto.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens {
		if bytes.Contains(encoded, []byte(token)) {
			t.Fatal("Plex response exposed a token")
		}
	}
	return res
}

func TestPlexLinkLifecycle(t *testing.T) {
	stub := newPlexStub(t)
	service, pool, cipher := newPlexService(t, stub.account.URL, stub.account.Client())
	api := servePlex(t, service)

	started := plexCall(t, api.StartPlexLink, &pb.StartPlexLinkRequest{})
	if started.GetPinId() != firstPINID || started.GetExpiresAt() == nil || !started.GetExpiresAt().AsTime().Equal(stub.expiresAt) {
		t.Fatalf("start = %v; want PIN %d expiring at %v", started, firstPINID, stub.expiresAt)
	}
	authURL, err := url.Parse(started.GetAuthUrl())
	if err != nil {
		t.Fatal(err)
	}
	params, err := url.ParseQuery(strings.TrimPrefix(authURL.EscapedFragment(), "?"))
	clients, _, _ := stub.history()
	if err != nil || authURL.Scheme != "https" || authURL.Host != "app.plex.tv" || authURL.Path != "/auth" ||
		len(clients) != 1 || clients[0] == "" || params.Get("clientID") != clients[0] ||
		params.Get("code") != pinCode || params.Get("context[device][product]") != "Armadarr" {
		t.Fatalf("start returned an invalid Plex auth URL: %v", authURL)
	}
	check := &pb.CheckPlexLinkRequest{PinId: started.GetPinId()}
	if pending := plexCall(t, api.CheckPlexLink, check); pending.GetLinked() {
		t.Fatalf("unapproved PIN linked the account: %v", pending)
	}
	assertNoLinkSetting(t, pool)

	before := time.Now()
	stub.configure(stubOptions{approvedToken: accountToken})
	completed := plexCall(t, api.CheckPlexLink, check)
	if !completed.GetLinked() {
		t.Fatal("approved PIN did not link the account")
	}
	linked := completed.GetLink()
	assertLink(t, linked, "", "")
	linkedAt := linked.GetLinkedAt().AsTime()
	if linkedAt.Before(before.Truncate(time.Second)) || linkedAt.After(time.Now()) {
		t.Fatalf("linked_at = %v; want the time of PIN approval", linkedAt)
	}
	if got := plexCall(t, api.GetPlex, &pb.GetPlexRequest{}).GetLink(); !proto.Equal(got, linked) {
		t.Fatalf("GetPlex = %v; want %v", got, linked)
	}
	saved := readLinkSetting(t, pool, cipher)
	if saved.ClientID != clients[0] || saved.AccountToken != accountToken || !saved.LinkedAt.Equal(linkedAt) || saved.Server != nil || saved.User != nil {
		t.Fatal("approved PIN did not persist the account credentials and timestamp without a target")
	}

	targets := plexCall(t, api.ListPlexTargets, &pb.ListPlexTargetsRequest{})
	wantTargets := &pb.ListPlexTargetsResponse{
		Servers: []*pb.PlexServer{{MachineIdentifier: mainServer, Name: "NAS"}, {MachineIdentifier: otherServer, Name: "Second NAS"}},
		Users:   []*pb.PlexUser{{Uuid: ownerUUID, Title: "Owner", Owner: true}, {Uuid: managedUUID, Title: "Managed", Protected: true}},
	}
	// Only the Home user ordering is specified.
	slices.SortFunc(targets.Servers, func(a, b *pb.PlexServer) int {
		return strings.Compare(a.GetMachineIdentifier(), b.GetMachineIdentifier())
	})
	if !proto.Equal(targets, wantTargets) {
		t.Fatalf("targets = %v; want %v", targets, wantTargets)
	}

	managed := &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: managedUUID, Pin: homePIN}
	selected := plexCall(t, api.SelectPlexTarget, managed).GetLink()
	assertLink(t, selected, "NAS", "Managed")
	if got := plexCall(t, api.GetPlex, &pb.GetPlexRequest{}).GetLink(); !proto.Equal(got, selected) {
		t.Fatalf("GetPlex after selection = %v; want %v", got, selected)
	}
	_, probes, pins := stub.history()
	if !slices.Equal(probes, []string{"/refused/identity", "/wrong/identity", "/main/identity"}) || !slices.Equal(pins, []string{homePIN}) {
		t.Fatalf("identity probes = %v; switches = %d, want one with the supplied PIN", probes, len(pins))
	}
	saved = readLinkSetting(t, pool, cipher)
	if saved.Server == nil || saved.Server.MachineID != mainServer || saved.Server.URL != stub.pms.URL+"/main" || saved.Server.Token != serverToken ||
		saved.User == nil || saved.User.UUID != managedUUID || saved.User.Token != userToken {
		t.Fatal("selection did not persist the verified connection and separate server/user tokens")
	}
	seedAppliedState(t, pool)

	started = plexCall(t, api.StartPlexLink, &pb.StartPlexLinkRequest{})
	clients, _, _ = stub.history()
	if len(clients) != 2 || clients[1] != clients[0] {
		t.Fatalf("second sign-in sent a different Plex client identifier: %v", clients)
	}
	stub.configure(stubOptions{approvedToken: relinkedToken})
	relinked := plexCall(t, api.CheckPlexLink, &pb.CheckPlexLinkRequest{PinId: started.GetPinId()})
	if !relinked.GetLinked() {
		t.Fatal("second sign-in did not link the account")
	}
	assertLink(t, relinked.GetLink(), "NAS", "Managed")
	saved = readLinkSetting(t, pool, cipher)
	if saved.AccountToken != relinkedToken || saved.ClientID != clients[0] || saved.Server == nil || saved.Server.Token != serverToken ||
		saved.User == nil || saved.User.Token != userToken {
		t.Fatal("signing in again did not replace only the account credentials")
	}
	targets = plexCall(t, api.ListPlexTargets, &pb.ListPlexTargetsRequest{})
	if targets.GetSelectedServer() != mainServer || targets.GetSelectedUser() != managedUUID {
		t.Fatalf("saved selection = (%q, %q); want (%q, %q)", targets.GetSelectedServer(), targets.GetSelectedUser(), mainServer, managedUUID)
	}
	assertAppliedState(t, pool, 1, 1, 2)

	owner := &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: ownerUUID}
	assertLink(t, plexCall(t, api.SelectPlexTarget, owner).GetLink(), "NAS", "Owner")
	saved = readLinkSetting(t, pool, cipher)
	if saved.User == nil || saved.User.UUID != ownerUUID || saved.User.Token != "" || saved.Server == nil || saved.Server.Token != serverToken {
		t.Fatal("owner selection did not retain only the server's token")
	}
	assertAppliedState(t, pool, 1, 0, 2)
	var ratingKey string
	if err := pool.scan(t.Context(), `SELECT rating_key FROM plex_items`, &ratingKey); err != nil || ratingKey != "42" {
		t.Fatalf("rating key after user change = %q, %v; want the original key", ratingKey, err)
	}

	execSQL(t, pool, seedPart)
	other := &pb.SelectPlexTargetRequest{MachineIdentifier: otherServer, UserUuid: ownerUUID}
	assertLink(t, plexCall(t, api.SelectPlexTarget, other).GetLink(), "Second NAS", "Owner")
	assertAppliedState(t, pool, 0, 0, 0)

	execSQL(t, pool, seedSyncRows)
	plexCall(t, api.UnlinkPlex, &pb.UnlinkPlexRequest{})
	assertNoLinkSetting(t, pool)
	assertAppliedState(t, pool, 0, 0, 0)
	if got := plexCall(t, api.GetPlex, &pb.GetPlexRequest{}).GetLink(); !proto.Equal(got, &pb.PlexLink{}) {
		t.Fatalf("GetPlex after unlink = %v; want empty link", got)
	}
}

func assertLink(t *testing.T, link *pb.PlexLink, server, user string) {
	t.Helper()
	if !link.GetAccountLinked() || link.GetServerName() != server || link.GetUserTitle() != user || link.GetLinkedAt() == nil || !link.GetLinkedAt().IsValid() {
		t.Fatalf("link = %v; want a linked account with server %q and user %q", link, server, user)
	}
}

type sealedLink struct {
	ClientID     string    `json:"client_identifier"`
	AccountToken string    `json:"account_token"`
	LinkedAt     time.Time `json:"linked_at"`
	Server       *struct {
		MachineID string `json:"machine_identifier"`
		URL       string `json:"url"`
		Token     string `json:"token"`
	} `json:"server"`
	User *struct {
		UUID  string `json:"uuid"`
		Token string `json:"token"`
	} `json:"user"`
}

func readLinkSetting(t *testing.T, pool plexDB, cipher *secrets.Cipher) sealedLink {
	t.Helper()
	plain, err := cipher.Open(rawLinkSetting(t, pool), "settings.value:plex.link")
	if err != nil {
		t.Fatalf("open sealed link setting: %v", err)
	}
	if bytes.Contains(plain, []byte(`"`+homePIN+`"`)) {
		t.Fatal("Plex Home PIN was persisted")
	}
	var link sealedLink
	if err := json.Unmarshal(plain, &link); err != nil {
		t.Fatalf("decode link setting: %v", err)
	}
	return link
}

func rawLinkSetting(t *testing.T, pool plexDB) string {
	t.Helper()
	var sealed string
	if err := pool.scan(t.Context(), `SELECT value FROM settings WHERE key = 'plex.link'`, &sealed); err != nil {
		t.Fatal(err)
	}
	return sealed
}

func assertNoLinkSetting(t *testing.T, pool plexDB) {
	t.Helper()
	var saved bool
	if err := pool.scan(t.Context(), `SELECT EXISTS (SELECT 1 FROM settings WHERE key = 'plex.link')`, &saved); err != nil || saved {
		t.Fatalf("saved link exists = %v, %v; want no setting", saved, err)
	}
}

func execSQL(t *testing.T, pool plexDB, sql string) {
	t.Helper()
	if err := pool.exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

const seedPart = `INSERT INTO plex_parts (media_file_id, path, size_bytes, modified_at, part_id, audio_language, checked_at)
	SELECT id, path, size_bytes, modified_at, '89', 'fr', now() FROM media_files;`

const seedSyncRows = `INSERT INTO plex_items (movie_id, path, scanned_at, checked_at, rating_key)
	SELECT id, path, now(), now(), '42' FROM movies;
	` + seedPart + `
	INSERT INTO issues (source, scope, subject, reason, first_seen_at) VALUES
	('plex.sync', 'run', 'plex', 'plex_unreachable', now()),
	('plex.sync', 'movie/1', 'plex', 'plex_write_failed', now());`

func seedAppliedState(t *testing.T, pool plexDB) {
	t.Helper()
	execSQL(t, pool, `INSERT INTO quality_profiles (media_kind, name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score, trash_id)
		VALUES ('movie', 'HD', true, '[]', 'DVD', 0, 0, 0, 'plex-hd');
		INSERT INTO movies (tmdb_id, title, clean_title, overview, original_language, metadata_language, path, minimum_availability, quality_profile_id, added_at)
		SELECT 1, 'Movie', 'movie', '', 'fr', 'en', '/movies/Movie', 'released', id, now() FROM quality_profiles WHERE trash_id = 'plex-hd';
		INSERT INTO media_files (movie_id, path, size_bytes, modified_at, quality, quality_revision, added_at)
		SELECT id, path || '/Movie.mkv', 50, now(), 'DVD', 1, now() FROM movies;
		INSERT INTO issues (source, scope, subject, reason, first_seen_at) VALUES ('plex.verify', 'run', 'plex', 'plex_unreachable', now());`+seedSyncRows)
}

func assertAppliedState(t *testing.T, pool plexDB, items, parts, syncIssues int) {
	t.Helper()
	var got [4]int
	err := pool.scan(t.Context(), `SELECT (SELECT count(*) FROM plex_items), (SELECT count(*) FROM plex_parts),
		(SELECT count(*) FROM issues WHERE source = 'plex.sync'), (SELECT count(*) FROM issues WHERE source = 'plex.verify')`, &got[0], &got[1], &got[2], &got[3])
	if want := [4]int{items, parts, syncIssues, 1}; err != nil || got != want {
		t.Fatalf("(items, parts, sync issues, verify issues) = %v, %v; want %v", got, err, want)
	}
}

func TestUnreadableAccountCanBeReplacedOrUnlinked(t *testing.T) {
	stub := newPlexStub(t)
	service, pool, cipher := newPlexService(t, stub.account.URL, stub.account.Client())
	api := servePlex(t, service)
	seedAppliedState(t, pool)
	execSQL(t, pool, `INSERT INTO settings VALUES('plex.link','v1:old-key')`)
	if plexCall(t, api.GetPlex, &pb.GetPlexRequest{}).GetLink().GetAccountLinked() {
		t.Fatal("unusable account shown as linked")
	}
	started := plexCall(t, api.StartPlexLink, &pb.StartPlexLinkRequest{})
	assertAppliedState(t, pool, 1, 1, 2)
	stub.configure(stubOptions{approvedToken: accountToken})
	plexCall(t, api.CheckPlexLink, &pb.CheckPlexLinkRequest{PinId: started.GetPinId()})
	if readLinkSetting(t, pool, cipher).AccountToken != accountToken {
		t.Fatal("account not replaced")
	}
	assertAppliedState(t, pool, 0, 0, 0)
	execSQL(t, pool, `UPDATE settings SET value='v1:old-key' WHERE key='plex.link';`+seedSyncRows)
	plexCall(t, api.UnlinkPlex, &pb.UnlinkPlexRequest{})
	assertNoLinkSetting(t, pool)
	assertAppliedState(t, pool, 0, 0, 0)
}
