package indexers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/eztv"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/knaben"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/limetorrents"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/nyaa"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/torznab"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/yggreborn"
)

type solverStubDriver struct {
	stubDriver
	uses bool
}

func (driver solverStubDriver) UsesSolver(json.RawMessage) bool { return driver.uses }

func TestOnlyDriversThatUseTheSolverAreOpenedWithTheSolvingClient(t *testing.T) {
	for _, tc := range []struct {
		name    string
		driver  func(stubDriver) indexers.Driver
		solving bool
	}{
		{"without the declaration", func(stub stubDriver) indexers.Driver { return stub }, false},
		{"declining", func(stub stubDriver) indexers.Driver { return solverStubDriver{stub, false} }, false},
		{"accepting", func(stub stubDriver) indexers.Driver { return solverStubDriver{stub, true} }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newIndexersFixture(t)
			var opened *http.Client
			domain := fixture.new(tc.driver(stubDriver{kind: indexers.Torznab, open: func(_, _ json.RawMessage, client *http.Client) (indexers.Session, error) {
				opened = client
				return stubSession{recent: func(context.Context) ([]indexers.Release, error) { return nil, nil }}, nil
			}}))
			name := "Feed"
			row, err := domain.Create(t.Context(), indexers.Change{Name: &name, Settings: json.RawMessage(`{"url":"https://feed.example.test"}`)})
			must(t, err)
			enabled := true
			_, err = domain.Update(t.Context(), row.ID, indexers.Change{Enabled: &enabled})
			must(t, err)
			_, err = domain.Test(t.Context(), row.ID)
			must(t, err)
			want := fixture.client
			if tc.solving {
				want = fixture.solving
			}
			if opened != want {
				t.Fatalf("driver opened with the solving client = %v, want %v", opened == fixture.solving, tc.solving)
			}
		})
	}
}

func TestBuiltInDriversDeclareWhetherTheyUseTheSolver(t *testing.T) {
	for _, driver := range []indexers.Driver{eztv.Driver{}, knaben.Driver{}, limetorrents.Driver{}, nyaa.Driver{}} {
		user, ok := driver.(indexers.SolverUser)
		if !ok || !user.UsesSolver(json.RawMessage(`{}`)) {
			t.Errorf("%s does not use the solver", driver.Kind())
		}
	}
	if _, ok := any(yggreborn.Driver{}).(indexers.SolverUser); ok {
		t.Error("YggReborn can send its passkey to the solver")
	}
	feed := torznab.Driver{}
	for settings, want := range map[string]bool{
		`{"url":"https://feed.example.test"}`:                   false,
		`{"url":"https://feed.example.test","use_byparr":true}`: true,
		`not json`: false,
	} {
		if got := feed.UsesSolver(json.RawMessage(settings)); got != want {
			t.Errorf("Torznab UsesSolver(%s) = %v, want %v", settings, got, want)
		}
	}
}

func TestTorznabSettingsKeepTheByparrSwitch(t *testing.T) {
	fixture := newIndexersFixture(t)
	domain := fixture.new(torznab.Driver{})
	name := "Feed"
	row, err := domain.Create(t.Context(), indexers.Change{Name: &name, Settings: json.RawMessage(`{"url":"https://feed.example.test","use_byparr":true}`)})
	must(t, err)
	var stored struct {
		UseByparr bool `json:"use_byparr"`
	}
	must(t, json.Unmarshal(row.Settings, &stored))
	if !stored.UseByparr {
		t.Fatalf("stored settings = %s", row.Settings)
	}
}
