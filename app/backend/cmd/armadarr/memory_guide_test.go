package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

const (
	envMemoryGuideURL = "ARMADARR_MEMORY_GUIDE_URL"

	// memoryJunkBytes pads the fixture archive to about the size of the real guide's download.
	memoryJunkBytes = 25_000_000

	memoryMovieProfile  = "90a3370d2d30cbaf08d9c23b856a12c8"
	memorySeriesProfile = "72dae194fc92bf828f32cde7744e51a1"
)

// memoryGuideServer serves, from the parent process so its memory is not measured, the fixture
// guide plus one unrelated incompressible entry, which brings the download to the real size.
func memoryGuideServer(t *testing.T) *httptest.Server {
	t.Helper()
	file := filepath.Join(t.TempDir(), "guide.tar.gz")
	writeMemoryGuide(t, file)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, file)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeMemoryGuide(t *testing.T, dest string) {
	t.Helper()
	src, err := os.Open("testdata/trash-guide.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	gzipReader, err := gzip.NewReader(src)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(dest) //nolint:gosec // a path under the test's temporary directory
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	gzipWriter := gzip.NewWriter(out)
	tarWriter := tar.NewWriter(gzipWriter)
	tarReader := tar.NewReader(gzipReader)
	for {
		hdr, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := tarWriter.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(tarWriter, tarReader); err != nil { //nolint:gosec // the repository fixture
			t.Fatal(err)
		}
	}
	junk := &tar.Header{Name: "Guides-master/assets/unrelated.bin", Mode: 0o644, Size: memoryJunkBytes, Typeflag: tar.TypeReg}
	if err := tarWriter.WriteHeader(junk); err != nil {
		t.Fatal(err)
	}
	noise := rand.NewChaCha8([32]byte{1})
	if _, err := io.CopyN(tarWriter, noise, memoryJunkBytes); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("guide archive: %d bytes", info.Size())
}

// syncMemoryGuide waits for the guide download, selects one movie and one series profile, and waits
// until both are stored.
func syncMemoryGuide(t *testing.T, client *connect.Client, done <-chan error) {
	t.Helper()
	sync := armadarrv1connect.NewProfileSyncServiceClient(client)
	profiles := armadarrv1connect.NewProfileServiceClient(client)
	eventually(t, done, "guide download", func() bool {
		_, err := sync.GetGuide(t.Context(), &armadarrv1.GetGuideRequest{})
		return err == nil
	})
	_, err := sync.UpdateSyncSettings(t.Context(), &armadarrv1.UpdateSyncSettingsRequest{Settings: &armadarrv1.ProfileSyncSettings{
		Movie:  &armadarrv1.ProfileKindSelection{QualityProfiles: []*armadarrv1.SelectedQualityProfile{{TrashId: memoryMovieProfile}}},
		Series: &armadarrv1.ProfileKindSelection{QualityProfiles: []*armadarrv1.SelectedQualityProfile{{TrashId: memorySeriesProfile}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[armadarrv1.ProfileMediaKind]string{
		armadarrv1.ProfileMediaKind_PROFILE_MEDIA_KIND_MOVIE:  memoryMovieProfile,
		armadarrv1.ProfileMediaKind_PROFILE_MEDIA_KIND_SERIES: memorySeriesProfile,
	} {
		eventually(t, done, "synced profile "+want, func() bool {
			res, err := profiles.ListQualityProfiles(t.Context(), &armadarrv1.ListQualityProfilesRequest{MediaKind: kind})
			if err != nil {
				return false
			}
			for _, p := range res.GetProfiles() {
				if p.GetTrashId() == want {
					return true
				}
			}
			return false
		})
	}
}

func eventually(t *testing.T, done <-chan error, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !ok() {
		select {
		case err := <-done:
			t.Fatalf("server stopped while waiting for %s: %v", what, err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
