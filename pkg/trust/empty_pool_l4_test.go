package trust

import (
	"crypto/x509"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestL4_EmptyPoolIsLeftForTheTLSHandshakeToReport(t *testing.T) {
	if os.Getenv("L4_EMPTY_POOL_CHILD") != "" {
		l4EmptyPoolChild(t)
		return
	}
	if runtime.GOOS != "linux" {
		t.Skip("only on linux can the environment hide the system roots")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestL4_EmptyPoolIsLeftForTheTLSHandshakeToReport$", "-test.count=1")
	noFile, noDir := "SSL_CERT_FILE= ", "SSL_CERT_DIR= "
	cmd.Env = append(os.Environ(), "L4_EMPTY_POOL_CHILD=1", noFile, noDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}
}

func l4EmptyPoolChild(t *testing.T) {
	empty := x509.NewCertPool()
	if system, err := x509.SystemCertPool(); err != nil || !system.Equal(empty) {
		t.Fatal("setup: the system pool should be empty in the child")
	}
	pool, err := LoadPool(Options{})
	if err != nil {
		t.Fatalf("LoadPool failed on an empty pool: %v", err)
	}
	if pool == nil || !pool.Equal(empty) {
		t.Fatal("LoadPool should return the empty pool")
	}
}
