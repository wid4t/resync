package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateVersionAndPlatform(t *testing.T) {
	for _, tc := range []struct {
		current string
		latest  string
		want    bool
	}{
		{"v1.2.2", "v1.2.3", true},
		{"v1.2.3", "v1.2.3", false},
		{"v1.3.0", "v1.2.3", false},
		{"dev", "v1.2.3", true},
		{"v1.2.3", "invalid", false},
	} {
		if got := newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("newer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
	for _, tc := range []struct {
		os, arch, format, want string
	}{
		{"windows", "amd64", "", "resync_1.2.3_windows_amd64.msi"},
		{"darwin", "arm64", "", "resync_1.2.3_macos_universal.pkg"},
		{"linux", "amd64", "deb", "resync_1.2.3_linux_amd64.deb"},
		{"linux", "arm64", "rpm", "resync_1.2.3_linux_arm64.rpm"},
	} {
		name, _, err := packageName("v1.2.3", tc.os, tc.arch, tc.format)
		if err != nil || name != tc.want {
			t.Errorf("packageName(%s, %s, %s) = %q, %v", tc.os, tc.arch, tc.format, name, err)
		}
	}
	for _, tc := range []struct{ os, arch, format string }{
		{"linux", "amd64", ""}, {"windows", "arm64", ""}, {"windows", "amd64", "rpm"},
	} {
		if _, _, err := packageName("v1.2.3", tc.os, tc.arch, tc.format); err == nil {
			t.Errorf("accepted unsupported target %+v", tc)
		}
	}
}

func TestDownloadUpdateVerifiesInstaller(t *testing.T) {
	const name = "resync_2.0.0_windows_amd64.msi"
	packageData := []byte("fake installer for checksum verification")
	digest := sha256.Sum256(packageData)
	checksum := hex.EncodeToString(digest[:]) + "  " + name + "\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v2.0.0","assets":[{"name":%q},{"name":"SHA256SUMS.txt"}]}`, name)
		case "/download/v2.0.0/SHA256SUMS.txt":
			fmt.Fprint(w, checksum)
		case "/download/v2.0.0/" + name:
			w.Write(packageData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
	defer cancel()
	result, err := downloadUpdate(ctx, server.Client(), server.URL+"/latest", "v1.0.0", "windows", "amd64", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(result.path)) })
	got, err := os.ReadFile(result.path)
	if err != nil || string(got) != string(packageData) || !strings.Contains(result.command, result.path) || result.version != "v2.0.0" {
		t.Fatalf("incorrect verified update: %+v, %v", result, err)
	}
	current, err := downloadUpdate(ctx, server.Client(), server.URL+"/latest", "v2.0.0", "windows", "amd64", "")
	if err != nil || current.path != "" || current.version != "v2.0.0" {
		t.Fatalf("already-current release downloaded: %+v, %v", current, err)
	}
}

func TestDownloadUpdateRejectsBadChecksum(t *testing.T) {
	const name = "resync_2.0.0_linux_amd64.deb"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			fmt.Fprintf(w, `{"tag_name":"v2.0.0","assets":[{"name":%q},{"name":"SHA256SUMS.txt"}]}`, name)
		case "/download/v2.0.0/SHA256SUMS.txt":
			fmt.Fprintf(w, "%064d  %s\n", 0, name)
		case "/download/v2.0.0/" + name:
			fmt.Fprint(w, "not this checksum")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	_, err := downloadUpdate(context.Background(), server.Client(), server.URL+"/latest", "v1.0.0", "linux", "amd64", "deb")
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestInstallWindowsUpdate(t *testing.T) {
	result := updateResult{
		version: "v2.0.0",
		path:    `C:\Temp\resync update\resync_2.0.0_windows_amd64.msi`,
		command: `msiexec /i "C:\Temp\resync update\resync_2.0.0_windows_amd64.msi"`,
	}
	var out strings.Builder
	called := false
	err := installWindowsUpdate(context.Background(), &out, result, func(_ context.Context, path string) error {
		called = true
		if path != result.path {
			t.Errorf("wrong package path: %q", path)
		}
		return nil
	})
	if err != nil || !called || !strings.Contains(out.String(), "Installed v2.0.0") {
		t.Fatalf("installer not invoked or success not reported: %q, %v", out.String(), err)
	}
	failed := errors.New("exit status 1603")
	out.Reset()
	err = installWindowsUpdate(context.Background(), &out, result, func(context.Context, string) error { return failed })
	if !errors.Is(err, failed) || !strings.Contains(err.Error(), result.command) || strings.Contains(out.String(), "Installed v2.0.0.") {
		t.Fatalf("installer failure not reported: %q, %v", out.String(), err)
	}
}

func TestUpdateChecksumSelection(t *testing.T) {
	if _, err := expectedChecksum([]byte(strings.Repeat("0", 64)+"  other.msi\n"), "resync.msi"); err == nil {
		t.Fatal("accepted missing checksum")
	}
	entry := strings.Repeat("0", 64) + "  resync.msi\n"
	if _, err := expectedChecksum([]byte(entry+entry), "resync.msi"); err == nil {
		t.Fatal("accepted duplicate checksum")
	}
}
