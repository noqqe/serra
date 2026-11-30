package serra

import (
	"net"
	"strings"
	"testing"
)

func TestExecuteVersion(t *testing.T) {
	rootCmd.SetArgs([]string{"--version"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	stdout, _ := captureOutput(t, Execute)
	if !strings.Contains(stdout, Version) {
		t.Errorf("--version output %q does not contain Version %q", stdout, Version)
	}
}

func TestExecuteUnknownCommandIsFatal(t *testing.T) {
	rootCmd.SetArgs([]string{"no-such-command"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	stderr := expectFatal(t, Execute)
	if !strings.Contains(stderr, "no-such-command") {
		t.Errorf("stderr %q does not name the unknown command", stderr)
	}
}

// startWeb blocks serving forever on success, so only its failure path is
// tested: binding to a port that is already taken returns immediately.
func TestStartWebAddressInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	origAddr, origPort := address, port
	t.Cleanup(func() { address, port = origAddr, origPort })
	address = "127.0.0.1"
	port = uint64(ln.Addr().(*net.TCPAddr).Port)

	if err := startWeb(); err == nil {
		t.Fatal("startWeb() on a taken port returned nil, want an error")
	}
}
