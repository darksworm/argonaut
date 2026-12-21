package trust

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// p13CA returns a fresh self-signed CA certificate as PEM.
func p13CA(t *testing.T, name string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// p13Isolate clears the environment variables LoadPool reads.
func p13Isolate(t *testing.T) {
	t.Setenv("SSL_CERT_FILE", "")
	t.Setenv("SSL_CERT_DIR", "")
}

func p13Write(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// p13WantPool is the system pool plus the given PEM blocks.
func p13WantPool(t *testing.T, pems ...[]byte) *x509.CertPool {
	t.Helper()
	pool, err := x509.SystemCertPool()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pems {
		if !pool.AppendCertsFromPEM(p) {
			t.Fatal("bad test PEM")
		}
	}
	return pool
}

func p13PoolOK(t *testing.T, opts Options, want *x509.CertPool) {
	t.Helper()
	pool, err := LoadPool(opts)
	if err != nil {
		t.Fatalf("LoadPool(%+v): unexpected error %v", opts, err)
	}
	if !pool.Equal(want) {
		t.Errorf("LoadPool(%+v): pool differs from the expected one", opts)
	}
}

func p13PoolErr(t *testing.T, opts Options, want string) error {
	t.Helper()
	pool, err := LoadPool(opts)
	if err == nil || err.Error() != want {
		t.Errorf("LoadPool(%+v) error:\n got: %v\nwant: %s", opts, err, want)
	}
	if pool != nil {
		t.Errorf("LoadPool(%+v): want nil pool with the error", opts)
	}
	return err
}

func TestChar_P13_TrustNoExtrasIsSystemPool(t *testing.T) {
	p13Isolate(t)
	p13PoolOK(t, Options{}, p13WantPool(t))
	p13PoolOK(t, Options{CACertFile: "   ", CACertDir: " \t "}, p13WantPool(t))
}

// The system pool is loaded once per process, so its failure path runs in a
// child process: SSL_CERT_FILE names a directory there, which makes
// x509.SystemCertPool fail, and LoadPool falls back to an empty pool.
func TestChar_P13_TrustSystemPoolFailure(t *testing.T) {
	if os.Getenv("P13_CHILD_CA_FILE") != "" {
		p13SystemPoolFailureChild(t, os.Getenv("P13_CHILD_CA_FILE"))
		return
	}
	dir := t.TempDir()
	caFile := p13Write(t, filepath.Join(dir, "ca.pem"), p13CA(t, "only"))
	cmd := exec.Command(os.Args[0], "-test.run=^TestChar_P13_TrustSystemPoolFailure$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "P13_CHILD_CA_FILE="+caFile, "SSL_CERT_FILE="+dir, "SSL_CERT_DIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}
}

func p13SystemPoolFailureChild(t *testing.T, caFile string) {
	if _, err := x509.SystemCertPool(); err == nil {
		t.Fatal("setup: the system pool should fail in the child")
	}
	ca, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	want := x509.NewCertPool()
	want.AppendCertsFromPEM(ca)
	pool, err := LoadPool(Options{CACertFile: caFile})
	if err != nil || !pool.Equal(want) {
		t.Fatalf("LoadPool = %v, %v; want only the given CA", pool, err)
	}
}

func TestChar_P13_TrustCAFileFlagAndEnv(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	ca1, ca2 := p13CA(t, "flag-ca"), p13CA(t, "env-ca")
	flagFile := p13Write(t, filepath.Join(dir, "flag.pem"), ca1)
	envFile := p13Write(t, filepath.Join(dir, "env.anything"), ca2)
	p13PoolOK(t, Options{CACertFile: flagFile}, p13WantPool(t, ca1))
	t.Setenv("SSL_CERT_FILE", envFile)
	p13PoolOK(t, Options{}, p13WantPool(t, ca2))
	p13PoolOK(t, Options{CACertFile: flagFile}, p13WantPool(t, ca1))
	p13PoolOK(t, Options{CACertFile: "  "}, p13WantPool(t, ca2))
}

func TestChar_P13_TrustCAFileErrors(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.pem")
	err := p13PoolErr(t, Options{CACertFile: missing},
		"failed to read CA cert file "+missing+": open "+missing+": no such file or directory")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("want a wrapped fs.ErrNotExist, got %v", err)
	}
	junk := p13Write(t, filepath.Join(dir, "junk.pem"), []byte("not a certificate"))
	p13PoolErr(t, Options{CACertFile: junk}, "no valid certificates found in "+junk)
	t.Setenv("SSL_CERT_FILE", junk)
	p13PoolErr(t, Options{}, "no valid certificates found in "+junk)
	p13PoolErr(t, Options{CACertFile: missing, CACertDir: filepath.Join(dir, "nodir")},
		"failed to read CA cert file "+missing+": open "+missing+": no such file or directory")
}

func TestChar_P13_TrustCADirWalk(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	ca1, ca2, ca3 := p13CA(t, "one"), p13CA(t, "two"), p13CA(t, "three")
	p13Write(t, filepath.Join(dir, "one.pem"), ca1)
	p13Write(t, filepath.Join(dir, "sub", "deeper", "TWO.CRT"), ca2)
	p13Write(t, filepath.Join(dir, "three.txt"), ca3)
	p13Write(t, filepath.Join(dir, "three.pem.bak"), ca3)
	p13PoolOK(t, Options{CACertDir: dir}, p13WantPool(t, ca1, ca2))
	t.Setenv("SSL_CERT_DIR", dir)
	p13PoolOK(t, Options{}, p13WantPool(t, ca1, ca2))
}

func TestChar_P13_TrustCADirIsAFile(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	ca := p13CA(t, "file-as-dir")
	pemFile := p13Write(t, filepath.Join(dir, "single.pem"), ca)
	txtFile := p13Write(t, filepath.Join(dir, "single.txt"), ca)
	p13PoolOK(t, Options{CACertDir: pemFile}, p13WantPool(t, ca))
	p13PoolOK(t, Options{CACertDir: txtFile}, p13WantPool(t))
}

func TestChar_P13_TrustCADirAndFileTogether(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	ca1, ca2 := p13CA(t, "file"), p13CA(t, "dir")
	file := p13Write(t, filepath.Join(dir, "f.pem"), ca1)
	p13Write(t, filepath.Join(dir, "d", "d.pem"), ca2)
	p13PoolOK(t, Options{CACertFile: file, CACertDir: filepath.Join(dir, "d")}, p13WantPool(t, ca1, ca2))
}

func TestChar_P13_TrustMissingDirs(t *testing.T) {
	p13Isolate(t)
	dir := t.TempDir()
	ca := p13CA(t, "good")
	good := filepath.Join(dir, "good")
	p13Write(t, filepath.Join(good, "g.pem"), ca)
	missing := filepath.Join(dir, "missing")
	err := p13PoolErr(t, Options{CACertDir: missing},
		"failed to load certificates from directory "+missing+": stat "+missing+": no such file or directory")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("want a wrapped fs.ErrNotExist, got %v", err)
	}
	p13PoolErr(t, Options{CACertDir: " " + missing + " "},
		"failed to load certificates from directory "+missing+": stat "+missing+": no such file or directory")
	p13PoolOK(t, Options{CACertDir: missing + ":"}, p13WantPool(t))
	p13PoolOK(t, Options{CACertDir: missing + ":" + good}, p13WantPool(t, ca))
	p13PoolOK(t, Options{CACertDir: " :: " + good + " : "}, p13WantPool(t, ca))
	t.Setenv("SSL_CERT_DIR", missing)
	p13PoolOK(t, Options{}, p13WantPool(t))
	t.Setenv("SSL_CERT_DIR", missing+":"+good)
	p13PoolOK(t, Options{}, p13WantPool(t, ca))
}

func TestChar_P13_TrustCADirErrors(t *testing.T) {
	p13Isolate(t)
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	junk := p13Write(t, filepath.Join(bad, "junk.pem"), []byte("garbage"))
	p13PoolErr(t, Options{CACertDir: bad},
		"failed to load certificates from directory "+bad+": no valid certificates found in "+junk)

	dangling := filepath.Join(base, "dangling")
	link := filepath.Join(dangling, "gone.pem")
	if err := os.MkdirAll(dangling, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "nowhere.pem"), link); err != nil {
		t.Fatal(err)
	}
	p13PoolErr(t, Options{CACertDir: dangling},
		"failed to load certificates from directory "+dangling+": failed to read CA cert file "+link+": open "+link+": no such file or directory")

	file := p13Write(t, filepath.Join(base, "plain"), []byte("x"))
	under := filepath.Join(file, "sub")
	p13PoolErr(t, Options{CACertDir: under},
		"failed to load certificates from directory "+under+": lstat "+under+": not a directory")
	t.Setenv("SSL_CERT_DIR", under)
	p13PoolErr(t, Options{},
		"failed to load certificates from directory "+under+": lstat "+under+": not a directory")
}

func TestChar_P13_TrustCADirStopsAtFirstBadDir(t *testing.T) {
	p13Isolate(t)
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	junk := p13Write(t, filepath.Join(bad, "junk.pem"), []byte("garbage"))
	good := filepath.Join(base, "good")
	p13Write(t, filepath.Join(good, "g.pem"), p13CA(t, "g"))
	p13PoolErr(t, Options{CACertDir: good + ":" + bad},
		"failed to load certificates from directory "+bad+": no valid certificates found in "+junk)
}

// p13Transport returns the client's transport with DialContext checked and
// cleared, so the rest can be compared with reflect.DeepEqual.
func p13Transport(t *testing.T, hc *http.Client) *http.Transport {
	t.Helper()
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T", hc.Transport)
	}
	if tr.DialContext == nil {
		t.Error("DialContext is nil")
	}
	tr.DialContext = nil
	return tr
}

func p13WantTransport(tlsConfig *tls.Config) *http.Transport {
	return &http.Transport{
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   2,
	}
}

func p13CheckCtx(t *testing.T, ctx context.Context, hc *http.Client) {
	t.Helper()
	if got, _ := ctx.Value(oauth2.HTTPClient).(*http.Client); got != hc {
		t.Errorf("ctx carries %v, want the returned client", got)
	}
	if _, ok := ctx.Deadline(); ok || ctx.Done() != nil || ctx.Err() != nil {
		t.Error("ctx should be a plain background context")
	}
}

func TestChar_P13_TrustNewHTTPWithoutClientCert(t *testing.T) {
	pool := x509.NewCertPool()
	hc, ctx := NewHTTP(pool, nil, tls.VersionTLS13, 7*time.Second)
	tr := p13Transport(t, hc)
	if tr.TLSClientConfig.RootCAs != pool {
		t.Error("RootCAs is not the given pool")
	}
	want := p13WantTransport(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13})
	if !reflect.DeepEqual(tr, want) {
		t.Errorf("transport:\n got: %+v\nwant: %+v", tr, want)
	}
	if !reflect.DeepEqual(hc, &http.Client{Transport: tr}) {
		t.Errorf("client: %+v (timeout argument must be ignored)", hc)
	}
	p13CheckCtx(t, ctx, hc)
}

func TestChar_P13_TrustNewHTTPWithClientCert(t *testing.T) {
	cert := &tls.Certificate{Certificate: [][]byte{[]byte("leaf")}, PrivateKey: "key"}
	hc, ctx := NewHTTP(nil, cert, tls.VersionTLS12, 0)
	tr := p13Transport(t, hc)
	want := p13WantTransport(&tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*cert}})
	if !reflect.DeepEqual(tr, want) {
		t.Errorf("transport:\n got: %+v\nwant: %+v", tr, want)
	}
	cert.PrivateKey = "changed"
	if tr.TLSClientConfig.Certificates[0].PrivateKey != "key" {
		t.Error("the client certificate should be copied, not shared")
	}
	p13CheckCtx(t, ctx, hc)
	hc2, _ := NewHTTP(nil, nil, 0, 0)
	if hc2 == hc || hc2.Transport == hc.Transport {
		t.Error("each call should build a new client and transport")
	}
}
