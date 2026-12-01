package dbtest_test

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const holdEnv = "DBTEST_HOLD_CLUSTER"

func TestClusterStopsWhenTestBinaryIsKilled(t *testing.T) {
	//nolint:gosec // re-runs this test binary
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHoldCluster$", "-test.count=1")
	cmd.Env = append(os.Environ(), holdEnv+"=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var dir string
	for lines := bufio.NewScanner(out); dir == "" && lines.Scan(); {
		dir, _ = strings.CutPrefix(lines.Text(), "cluster: ")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if dir == "" {
		t.Fatal("the child did not start a cluster")
	}

	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			return
		}
	}
	t.Fatalf("cluster %s still exists after its test binary was killed", dir)
}

func TestHoldCluster(t *testing.T) {
	if os.Getenv(holdEnv) == "" {
		t.Skip("started by TestClusterStopsWhenTestBinaryIsKilled")
	}
	fmt.Println("cluster: " + dbtest.NewUnmigrated(t).SocketDir)
	time.Sleep(time.Minute)
}
