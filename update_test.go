package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestUpdateBinary(t *testing.T) {
	const payload = "new binary"
	sum := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(payload)))
	for _, tc := range []struct {
		name, tag, asset, digest, data string
		check, download, fail          bool
	}{
		{"latest", "v" + version, platformAsset(), sum, payload, false, false, false},
		{"older", "v0.0.1", platformAsset(), sum, payload, false, false, false},
		{"check", "v99.0.0", platformAsset(), sum, payload, true, false, false},
		{"install", "v99.0.0", platformAsset(), sum, payload, false, true, false},
		{"corrupted", "v99.0.0", platformAsset(), sum, "bad binary", false, true, true},
		{"truncated", "v99.0.0", platformAsset(), sum, "new", false, true, true},
		{"oversized", "v99.0.0", platformAsset(), sum, payload + "!", false, true, true},
		{"missing digest", "v99.0.0", platformAsset(), "", payload, false, false, true},
		{"missing platform", "v99.0.0", "other", sum, payload, false, false, true},
		{"invalid tag", "v99.0.0-beta", platformAsset(), sum, payload, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "cx")
			if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
				t.Fatal(err)
			}
			downloaded := false
			client := &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
				var body string
				switch r.URL.String() {
				case latestRelease:
					body = fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"digest":%q,"size":%d}]}`, tc.tag, tc.asset, tc.digest, len(payload))
				case "https://github.com/yhagus/cx/releases/download/" + tc.tag + "/" + platformAsset():
					downloaded = true
					body = tc.data
				default:
					t.Fatalf("unexpected URL %s", r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			err := updateBinary(t.Context(), client, target, tc.check)
			if (err != nil) != tc.fail || downloaded != tc.download {
				t.Fatalf("downloaded=%v, error=%v", downloaded, err)
			}
			want := "original"
			if tc.download && !tc.fail {
				want = payload
			}
			got, err := os.ReadFile(target)
			if err != nil || string(got) != want {
				t.Fatalf("binary %q: %v", got, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("leftover files: %v %v", entries, err)
			}
		})
	}
}

func TestUpdateArguments(t *testing.T) {
	if err := run([]string{"update", "--force"}); err == nil {
		t.Fatal("unexpected flag accepted")
	}
	a, _ := versionParts("0.10.0")
	if len(a) != 3 || a[1] != 10 {
		t.Fatalf("invalid numeric version %v", a)
	}
}
