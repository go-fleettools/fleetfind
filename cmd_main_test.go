package main

// main() is driven as a child process: the test binary re-runs itself with
// FLEETFIND_ARGS set, and TestChildMain hands those arguments to main().

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestChildMain is not a test: it is the child process of runMain. Without
// FLEETFIND_ARGS it does nothing. (No TestMain: mutsweep's triage adds its own.)
func TestChildMain(t *testing.T) {
	args, ok := os.LookupEnv("FLEETFIND_ARGS")
	if !ok {
		return
	}
	os.Args = append([]string{"fleetfind"}, strings.Fields(args)...)
	main()
	os.Exit(0)
}

// runMain runs main() with args and returns its exit code, stdout and stderr.
func runMain(t *testing.T, args string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestChildMain$")
	cmd.Env = append(os.Environ(), "FLEETFIND_ARGS="+args)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		t.Fatal(err)
	}
	return code, o.String(), e.String()
}

// inventory writes a one-repository inventory and returns its path.
func inventory(t *testing.T) string {
	t.Helper()
	at := filepath.Join(t.TempDir(), "inventory.json")
	c := &cache{Taken: time.Now(), Orgs: 1, Repos: []repo{{Org: "o", Name: "stats", Desc: "statistics", Pushed: "p", Lang: "Go"}}}
	if err := save(at, c); err != nil {
		t.Fatal(err)
	}
	return at
}

func sparse(t *testing.T, at string, n int64) {
	t.Helper()
	if err := os.WriteFile(at, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(at, n); err != nil {
		t.Fatal(err)
	}
}

func TestAnIndexOverItsCapStopsAQueryWithExit1(t *testing.T) {
	at := inventory(t)
	sparse(t, indexPath(at), maxIndexFile+1)
	code, out, errOut := runMain(t, "-cache "+at+" stats")
	if code != 1 || !strings.Contains(errOut, "refused") || out != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestACorruptIndexOnlyDowngradesAQuery(t *testing.T) {
	at := inventory(t)
	if err := os.WriteFile(indexPath(at), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runMain(t, "-cache "+at+" stats")
	if code != 0 || !strings.Contains(errOut, "no file and identifier index") || !strings.Contains(out, "o/stats") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestAnIndexOverItsCapStopsAReindexWithExit1(t *testing.T) {
	at := inventory(t)
	sparse(t, indexPath(at), maxIndexFile+1)
	code, _, errOut := runMain(t, "-index -cache "+at)
	if code != 1 || !strings.Contains(errOut, "refused") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestAnInventoryOverItsCapIsRefusedByAQuery(t *testing.T) {
	at := filepath.Join(t.TempDir(), "inventory.json")
	sparse(t, at, maxCacheFile+1)
	code, _, errOut := runMain(t, "-cache "+at+" stats")
	if code != 1 || !strings.Contains(errOut, "refused") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestAQueryWithNoWordExitsWith2(t *testing.T) {
	code, _, errOut := runMain(t, "-cache "+inventory(t))
	if code != 2 || !strings.Contains(errOut, "give one or more words") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestAQueryWithNothingFoundSaysSoAndExits0(t *testing.T) {
	code, out, _ := runMain(t, "-cache "+inventory(t)+" zzzzqqqq")
	if code != 0 || !strings.Contains(out, "nothing") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}
