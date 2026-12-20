package plex_test

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

func TestPlexLinkAttemptErrors(t *testing.T) {
	stub := newPlexStub(t)
	service, pool, _ := newPlexService(t, stub.account.URL, stub.account.Client())
	api := servePlex(t, service)
	ctx := t.Context()
	start := &pb.StartPlexLinkRequest{}

	stub.configure(stubOptions{startStatus: http.StatusServiceUnavailable})
	_, err := api.StartPlexLink(ctx, start)
	assertPlexError(t, err, connect.CodeUnavailable)
	assertNoLinkSetting(t, pool)

	stub.configure(stubOptions{})
	first := plexCall(t, api.StartPlexLink, start)
	second := plexCall(t, api.StartPlexLink, start)
	_, err = api.CheckPlexLink(ctx, &pb.CheckPlexLinkRequest{PinId: first.GetPinId()})
	assertPlexError(t, err, connect.CodeNotFound)
	if got := plexCall(t, api.CheckPlexLink, &pb.CheckPlexLinkRequest{PinId: second.GetPinId()}); got.GetLinked() {
		t.Fatal("checking a replaced PIN should leave the newer attempt pending")
	}

	stub.configure(stubOptions{expired: true})
	expired := plexCall(t, api.StartPlexLink, start)
	check := &pb.CheckPlexLinkRequest{PinId: expired.GetPinId()}
	_, err = api.CheckPlexLink(ctx, check)
	assertPlexError(t, err, connect.CodeFailedPrecondition)
	_, err = api.CheckPlexLink(ctx, check)
	assertPlexError(t, err, connect.CodeNotFound)
	assertNoLinkSetting(t, pool)
}

func TestPlexTargetErrorsLeaveSavedStateUnchanged(t *testing.T) {
	stub := newPlexStub(t)
	service, pool, _ := newPlexService(t, stub.account.URL, stub.account.Client())
	api := servePlex(t, service)
	ctx := t.Context()
	list := &pb.ListPlexTargetsRequest{}

	_, err := api.ListPlexTargets(ctx, list)
	assertPlexError(t, err, connect.CodeFailedPrecondition)
	assertNoLinkSetting(t, pool)

	started := plexCall(t, api.StartPlexLink, &pb.StartPlexLinkRequest{})
	stub.configure(stubOptions{approvedToken: accountToken})
	if res := plexCall(t, api.CheckPlexLink, &pb.CheckPlexLinkRequest{PinId: started.GetPinId()}); !res.GetLinked() {
		t.Fatal("could not link fixture account")
	}
	plexCall(t, api.SelectPlexTarget, &pb.SelectPlexTargetRequest{MachineIdentifier: otherServer, UserUuid: ownerUUID})
	seedAppliedState(t, pool)
	sealed := rawLinkSetting(t, pool)

	for _, tc := range []struct {
		name      string
		options   stubOptions
		selection *pb.SelectPlexTargetRequest // nil lists targets
		want      connect.Code
	}{
		{name: "unauthorized account token", options: stubOptions{resourcesStatus: http.StatusUnauthorized}, want: connect.CodeFailedPrecondition},
		{name: "forbidden account token", options: stubOptions{resourcesStatus: http.StatusForbidden}, want: connect.CodeFailedPrecondition},
		{name: "failed resources request", options: stubOptions{resourcesStatus: http.StatusServiceUnavailable}, want: connect.CodeUnavailable},
		{name: "unowned server", selection: &pb.SelectPlexTargetRequest{MachineIdentifier: sharedServer, UserUuid: ownerUUID}, want: connect.CodeInvalidArgument},
		{name: "unknown user", selection: &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: "not-in-home"}, want: connect.CodeInvalidArgument},
		{name: "wrong PIN", selection: &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: managedUUID, Pin: wrongPIN}, want: connect.CodeInvalidArgument},
		{name: "missing user grant", options: stubOptions{missingUserGrant: true}, selection: &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: managedUUID, Pin: homePIN}, want: connect.CodeFailedPrecondition},
		{name: "no matching identity", options: stubOptions{wrongIdentity: true}, selection: &pb.SelectPlexTargetRequest{MachineIdentifier: mainServer, UserUuid: ownerUUID}, want: connect.CodeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub.configure(tc.options)
			var err error
			if tc.selection == nil {
				_, err = api.ListPlexTargets(t.Context(), list)
			} else {
				_, err = api.SelectPlexTarget(t.Context(), tc.selection)
			}
			assertPlexError(t, err, tc.want)
			if rawLinkSetting(t, pool) != sealed {
				t.Error("failed request changed the sealed Plex link")
			}
			assertAppliedState(t, pool, 1, 1, 2)
		})
	}
}

func assertPlexError(t *testing.T, err error, want connect.Code) {
	t.Helper()
	var wire *connect.Error
	if !errors.As(err, &wire) || wire.Code() != want {
		t.Fatalf("RPC returned %v; want %v", err, want)
	}
	for _, secret := range append([]string{homePIN, wrongPIN}, tokens...) {
		if strings.Contains(wire.Message(), secret) {
			t.Fatal("Plex error message exposed a credential")
		}
		for _, detail := range wire.Details() {
			if bytes.Contains(detail.Value, []byte(secret)) || bytes.Contains(detail.Debug, []byte(secret)) {
				t.Fatal("Plex error detail exposed a credential")
			}
		}
	}
}
