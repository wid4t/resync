package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const latestReleaseURL = "https://api.github.com/repos/wid4t/resync/releases/latest"
const maxReleaseResponse = 1 << 20
const maxPackageSize = 200 << 20

var releaseVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type release struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Pre     bool   `json:"prerelease"`
	Assets  []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

type updateResult struct {
	version string
	path    string
	command string
}

func versionParts(tag string) ([3]uint64, bool) {
	var parts [3]uint64
	matches := releaseVersion.FindStringSubmatch(tag)
	if matches == nil {
		return parts, false
	}
	for i := range parts {
		value, err := strconv.ParseUint(matches[i+1], 10, 64)
		if err != nil {
			return parts, false
		}
		parts[i] = value
	}
	return parts, true
}

func newer(latest, current string) bool {
	remote, ok := versionParts(latest)
	if !ok {
		return false
	}
	local, known := versionParts(current)
	if !known {
		return true
	}
	for i := range remote {
		if remote[i] != local[i] {
			return remote[i] > local[i]
		}
	}
	return false
}

func packageName(tag, goos, goarch, format string) (string, string, error) {
	if _, ok := versionParts(tag); !ok {
		return "", "", fmt.Errorf("invalid release version %q", tag)
	}
	v := strings.TrimPrefix(tag, "v")
	switch goos {
	case "windows":
		if goarch != "amd64" || format != "" {
			break
		}
		return "resync_" + v + "_windows_amd64.msi", "msiexec /i", nil
	case "darwin":
		if (goarch != "amd64" && goarch != "arm64") || format != "" {
			break
		}
		return "resync_" + v + "_macos_universal.pkg", "sudo installer -pkg", nil
	case "linux":
		if goarch != "amd64" && goarch != "arm64" {
			break
		}
		switch format {
		case "deb":
			return fmt.Sprintf("resync_%s_linux_%s.deb", v, goarch), "sudo apt install", nil
		case "rpm":
			return fmt.Sprintf("resync_%s_linux_%s.rpm", v, goarch), "sudo dnf install", nil
		case "":
			return "", "", errors.New("Linux requires --package deb or --package rpm")
		}
	}
	return "", "", fmt.Errorf("unsupported update target %s/%s with package %q", goos, goarch, format)
}

func getReleaseFile(ctx context.Context, client *http.Client, url string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("GET %s: response exceeds %d bytes", url, max)
	}
	return data, nil
}

func expectedChecksum(data []byte, name string) (string, error) {
	var result string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		if result != "" || len(fields[0]) != 64 {
			return "", fmt.Errorf("invalid or duplicate checksum for %s", name)
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return "", fmt.Errorf("invalid checksum for %s: %w", name, err)
		}
		result = fields[0]
	}
	if result == "" {
		return "", fmt.Errorf("missing checksum for %s", name)
	}
	return result, nil
}

func downloadUpdate(ctx context.Context, client *http.Client, apiURL, current, goos, goarch, format string) (result updateResult, err error) {
	// Validate platform and format before making a network request.
	if _, _, err = packageName("v1.0.0", goos, goarch, format); err != nil {
		return result, err
	}
	data, err := getReleaseFile(ctx, client, apiURL, maxReleaseResponse)
	if err != nil {
		return result, fmt.Errorf("fetch latest release: %w", err)
	}
	var latest release
	if err := json.Unmarshal(data, &latest); err != nil {
		return result, fmt.Errorf("parse latest release: %w", err)
	}
	if latest.Draft || latest.Pre {
		return result, errors.New("latest release is not stable")
	}
	name, installer, err := packageName(latest.TagName, goos, goarch, format)
	if err != nil {
		return result, err
	}
	result.version = latest.TagName
	if !newer(latest.TagName, current) {
		return result, nil
	}
	counts := map[string]int{}
	for _, asset := range latest.Assets {
		counts[asset.Name]++
	}
	if counts[name] != 1 || counts["SHA256SUMS.txt"] != 1 {
		return result, fmt.Errorf("release %s needs exactly one %s and SHA256SUMS.txt", latest.TagName, name)
	}
	// Only download assets from this repository and the validated release tag.
	base := "https://github.com/wid4t/resync/releases/download/" + latest.TagName + "/"
	if apiURL != latestReleaseURL {
		// Allow an injected local server for unit tests, never caller-controlled CLI input.
		base = strings.TrimSuffix(apiURL, "/latest") + "/download/" + latest.TagName + "/"
	}
	checksums, err := getReleaseFile(ctx, client, base+"SHA256SUMS.txt", maxReleaseResponse)
	if err != nil {
		return result, fmt.Errorf("fetch checksums: %w", err)
	}
	expected, err := expectedChecksum(checksums, name)
	if err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp("", "resync-update-*")
	if err != nil {
		return result, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
	if err != nil {
		return result, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("download package: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("download package: HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return result, err
	}
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(resp.Body, maxPackageSize+1))
	closeErr := file.Close()
	if copyErr != nil {
		return result, fmt.Errorf("download package: %w", copyErr)
	}
	if closeErr != nil {
		return result, closeErr
	}
	if size > maxPackageSize {
		return result, errors.New("release package exceeds 200 MiB")
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
		return result, errors.New("release package SHA-256 mismatch")
	}
	result.path = path
	quotedPath := "'" + strings.ReplaceAll(path, "'", "'\"'\"'") + "'"
	if goos == "windows" {
		quotedPath = "\"" + path + "\""
	}
	result.command = installer + " " + quotedPath
	if goos == "darwin" {
		result.command += " -target /"
	}
	return result, nil
}

func runUpdate(ctx context.Context, out io.Writer, current, format string) error {
	client := &http.Client{
		Timeout: 2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.Scheme != "https" {
				return errors.New("update download must stay on HTTPS with at most five redirects")
			}
			return nil
		},
	}
	result, err := downloadUpdate(ctx, client, latestReleaseURL, current, runtime.GOOS, runtime.GOARCH, format)
	if err != nil {
		return err
	}
	if result.path == "" {
		if current != result.version {
			fmt.Fprintf(out, "Current %s is newer than latest release %s\n", current, result.version)
		} else {
			fmt.Fprintf(out, "Already up to date: %s\n", result.version)
		}
		return nil
	}
	if _, ok := versionParts(current); !ok {
		fmt.Fprintf(out, "Current build %q has no release version; cannot determine whether this is an upgrade.\n", current)
	}
	fmt.Fprintf(out, "Verified %s package: %s\n", result.version, result.path)
	if runtime.GOOS == "windows" {
		return installWindowsUpdate(ctx, out, result, runMSI)
	}
	fmt.Fprintf(out, "After resync exits, install it with:\n%s\n", result.command)
	return nil
}

func runMSI(ctx context.Context, path string) error {
	cmd := exec.CommandContext(ctx, "msiexec.exe", "/i", path, "/passive", "/norestart")
	return cmd.Run()
}

func installWindowsUpdate(ctx context.Context, out io.Writer, result updateResult, install func(context.Context, string) error) error {
	fmt.Fprintf(out, "Installing %s via Windows Installer...\n", result.version)
	if err := install(ctx, result.path); err != nil {
		return fmt.Errorf("install %s: %w; package remains at %s; manual command: %s", result.version, err, result.path, result.command)
	}
	fmt.Fprintf(out, "Installed %s. Run 'resync -v' to verify the installed CLI.\n", result.version)
	return nil
}
