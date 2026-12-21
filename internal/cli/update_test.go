package cli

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
	if err := Run([]string{"update", "--force"}); err == nil {
		t.Fatal("unexpected flag accepted")
	}
	a, _ := versionParts("0.10.0")
	if len(a) != 3 || a[1] != 10 {
		t.Fatalf("invalid numeric version %v", a)
	}
}

func TestStartupUpdateChoices(t *testing.T) {
	for _, tc := range []struct {
		input          string
		install, never bool
	}{
		{"yes\n", true, false}, {"y\n", true, false}, {"No\n", false, false}, {"\n", true, false}, {"", false, false}, {"invalid\nNEVER\n", false, true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			root := t.TempDir()
			marker := filepath.Join(root, skipUpdates)
			installed := false
			var out strings.Builder
			err := (candidate{tag: "v99.0.0"}).prompt(strings.NewReader(tc.input), &out, marker, func() error { installed = true; return nil })
			if err != nil || installed != tc.install || !strings.Contains(out.String(), "v99.0.0") {
				t.Fatalf("installed=%v prompt=%q err=%v", installed, out.String(), err)
			}
			_, err = os.Stat(marker)
			if (err == nil) != tc.never {
				t.Fatalf("never marker: %v", err)
			}
			if tc.never {
				client := &http.Client{Transport: releaseTransport(func(*http.Request) (*http.Response, error) { t.Error("network access after Never"); return nil, io.EOF })}
				startupUpdate(t.Context(), root, client)()
			}
		})
	}
}

func TestStartupLookupOverlapsProfileWork(t *testing.T) {
	started := make(chan struct{})
	resume := make(chan struct{})
	client := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
		close(started)
		select {
		case <-resume:
			return nil, io.EOF
		case <-req.Context().Done():
			t.Error("lookup blocked startup")
			return nil, req.Context().Err()
		}
	})}
	finish := startupUpdate(t.Context(), t.TempDir(), client)
	<-started
	// The caller can complete profile selection while GitHub is still pending.
	s := state{Selected: "work", Accounts: []account{{Name: "work"}}}
	if name, err := s.chooseLaunchProfile(t.Context()); name != "work" || err != nil {
		t.Fatal(name, err)
	}
	close(resume)
	finish()
}
