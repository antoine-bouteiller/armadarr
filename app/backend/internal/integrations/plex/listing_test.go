package plex_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

func TestListItemsStreamsEachPageAndFollowsPlexOffsets(t *testing.T) {
	firstItem := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		start, size := query.Get("X-Plex-Container-Start"), query.Get("X-Plex-Container-Size")
		if n, err := strconv.Atoi(size); err != nil || n < 1 {
			t.Errorf("nonpositive page size: %q", size)
		}
		checkRequest(t, r, "GET", "/library/sections/3/all", "S", url.Values{
			"includeGuids": {"1"}, "X-Plex-Container-Start": {start}, "X-Plex-Container-Size": {size},
		})
		if calls.Add(1) > 3 {
			t.Error("listing did not stop after the last page")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch start {
		case "0":
			// A client buffering the array or the page will wait indefinitely for this response.
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"32","guid":"plex://movie/5d7768","Guid":[{"id":"tmdb://17"}]},`)
			w.(http.Flusher).Flush()
			select {
			case <-firstItem:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, `{"ratingKey":"33","Guid":[{"id":"tmdb://18"}]}],"size":2,"offset":0,"totalSize":4,"Meta":{"Type":[]}}}`)
		case "2":
			w.Header().Set("X-Plex-Container-Start", "2")
			w.Header().Set("X-Plex-Container-Total-Size", "4")
			fmt.Fprint(w, `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"98","Guid":[{"id":"tvdb://43"}]}]}}`)
		case "3":
			fmt.Fprint(w, `{"MediaContainer":{"size":1,"offset":3,"totalSize":4,"Metadata":[{"ratingKey":"99","Guid":[{"id":"tvdb://44"}]}]}}`)
		default:
			t.Errorf("unexpected page offset: %q", start)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	var items []plex.Item
	err := plex.New(server.URL, server.Client()).ListItems(ctx, clientID, "S", "3", func(item plex.Item) error {
		if len(items) == 0 {
			close(firstItem)
		}
		items = append(items, item)
		return nil
	})
	want := []plex.Item{
		{RatingKey: "32", GUIDs: []plex.GUID{{ID: "tmdb://17"}}},
		{RatingKey: "33", GUIDs: []plex.GUID{{ID: "tmdb://18"}}},
		{RatingKey: "98", GUIDs: []plex.GUID{{ID: "tvdb://43"}}},
		{RatingKey: "99", GUIDs: []plex.GUID{{ID: "tvdb://44"}}},
	}
	if err != nil || !reflect.DeepEqual(items, want) || calls.Load() != 3 {
		t.Fatalf("list items = %+v, %v after %d requests; want %+v in 3 requests", items, err, calls.Load(), want)
	}
}

func TestListItemsStopsOnCallbackError(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `{"MediaContainer":{"offset":0,"size":2,"totalSize":5,"Metadata":[{"ratingKey":"71"},{"ratingKey":"72"}]}}`)
	}))
	defer server.Close()

	stop := errors.New("stop looking")
	var got []string
	err := plex.New(server.URL, server.Client()).ListItems(t.Context(), clientID, "S", "3", func(item plex.Item) error {
		got = append(got, item.RatingKey)
		return stop
	})
	if !errors.Is(err, stop) || !reflect.DeepEqual(got, []string{"71"}) || requests.Load() != 1 {
		t.Errorf("callback stop: got items %v and error %v (%d requests)", got, err, requests.Load())
	}
}

func TestListItemsDoesNotTreatStalledPaginationAsComplete(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) != 1 {
			t.Error("listing retried an empty page")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"MediaContainer":{"offset":0,"size":0,"totalSize":2}}`)
	}))
	defer server.Close()

	err := plex.New(server.URL, server.Client()).ListItems(t.Context(), clientID, "S", "3", func(item plex.Item) error {
		t.Errorf("empty page yielded item %+v", item)
		return nil
	})
	if err == nil || requests.Load() != 1 {
		t.Errorf("stalled page produced error %v after %d requests", err, requests.Load())
	}
}
