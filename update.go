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
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const latestRelease = "https://api.github.com/repos/yhagus/cx/releases/latest"

type release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []struct {
		Name, Digest string
		Size         int64
	}
}

func versionParts(v string) ([]int, error) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil, errors.New("expected a stable x.y.z version")
	}
	numbers := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return nil, errors.New("invalid release version")
		}
		numbers[i] = n
	}
	return numbers, nil
}

func update(check bool) error {
	target, err := os.Executable()
	if err != nil {
		return err
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return errors.New("invalid release redirect")
		}
		return nil
	}}
	return updateBinary(ctx, client, target, check)
}

func fetchRelease(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "cx/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub release request failed: %s", resp.Status)
	}
	return resp.Body, nil
}

func platformAsset() string {
	name := "cx-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func updateBinary(ctx context.Context, client *http.Client, target string, check bool) error {
	stop := spinner("Checking for updates")
	defer stop()
	body, err := fetchRelease(ctx, client, latestRelease)
	if err != nil {
		return err
	}
	defer body.Close()
	var r release
	if err = json.NewDecoder(io.LimitReader(body, 2<<20)).Decode(&r); err != nil {
		return err
	}
	stop()
	if r.Draft || r.Prerelease || !strings.HasPrefix(r.Tag, "v") {
		return errors.New("expected a stable release tag")
	}
	latest, err := versionParts(r.Tag[1:])
	if err != nil {
		return err
	}
	installed, err := versionParts(version)
	if err != nil {
		return err
	}
	if slices.Compare(latest, installed) <= 0 {
		fmt.Printf("cx %s is up to date (latest release %s).\n", version, r.Tag)
		return nil
	}
	name := platformAsset()
	for _, a := range r.Assets {
		if a.Name != name {
			continue
		}
		digest, err := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
		if !strings.HasPrefix(a.Digest, "sha256:") || err != nil || len(digest) != sha256.Size || a.Size <= 0 || a.Size > 128<<20 {
			return errors.New("invalid release checksum or size")
		}
		if check {
			fmt.Printf("cx %s available (installed v%s). Run cx update to install.\n", r.Tag, version)
			return nil
		}
		url := "https://github.com/yhagus/cx/releases/download/" + r.Tag + "/" + name
		finish := spinner("Installing update")
		defer finish()
		binary, err := fetchRelease(ctx, client, url)
		if err != nil {
			return err
		}
		defer binary.Close()
		if err = installBinary(target, binary, a.Size, digest); err != nil {
			return fmt.Errorf("update %s: %w", target, err)
		}
		finish()
		fmt.Printf("Updated cx v%s to %s at %s.\n", version, r.Tag, target)
		return nil
	}
	return fmt.Errorf("release %s has no %s binary", r.Tag, name)
}

func installBinary(target string, src io.Reader, size int64, digest []byte) error {
	original, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if !original.Mode().IsRegular() {
		return errors.New("expected a regular executable")
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".cx-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(src, size+1))
	if err != nil {
		return err
	}
	if n != size || !slices.Equal(h.Sum(nil), digest) {
		return errors.New("release size or SHA-256 mismatch")
	}
	if err = tmp.Chmod(original.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	current, err := os.Lstat(target)
	if err != nil || !os.SameFile(original, current) {
		return errors.New("installation changed during update")
	}
	if runtime.GOOS != "windows" {
		return os.Rename(tmp.Name(), target)
	}
	// Windows may allow a running image to be renamed but not replaced.
	backup := tmp.Name() + ".old"
	if err = os.Rename(target, backup); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), target); err != nil {
		if rollback := os.Rename(backup, target); rollback != nil {
			return fmt.Errorf("%w. Restore %s manually: %v", err, backup, rollback)
		}
		return err
	}
	if err = os.Remove(backup); err != nil {
		fmt.Fprintf(os.Stderr, "Previous binary can be removed after exit: %s\n", backup)
	}
	return nil
}
