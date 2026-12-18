package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRollout(t *testing.T, home, id, cwd, source string) string {
	t.Helper()
	path := filepath.Join(home, "sessions", "2026", "12", "15", "rollout-2026-12-15T10-00-00-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"source":%s}}`+"\n", id, cwd, source)
	if err := os.WriteFile(path, []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHistoryAcrossProfiles(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	project := filepath.Join(home, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	if err := edit("add", "work"); err != nil {
		t.Fatal(err)
	}
	if err := edit("use", "work"); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	const mine, theirs, helper, elsewhere = "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002", "00000000-0000-4000-8000-000000000003", "00000000-0000-4000-8000-000000000004"
	writeRollout(t, s.profile("work"), mine, project, `"cli"`)
	writeRollout(t, s.profile(primary), theirs, project, `"vscode"`)
	writeRollout(t, s.profile(primary), helper, project, `{"subagent":"review"}`)
	writeRollout(t, s.profile(primary), elsewhere, home, `"cli"`)
	if err := os.WriteFile(filepath.Join(s.profile(primary), "session_index.jsonl"), []byte(`{"id":"`+theirs+`","thread_name":"Old name","updated_at":"2026-01-01"}`+"\n"+`{"id":"`+theirs+`","thread_name":"Desktop chat","updated_at":"2026-02-01"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	threads := s.history()
	if len(threads) != 2 {
		t.Fatalf("want this project's two user threads, got %+v", threads)
	}
	var shared savedThread
	for _, th := range threads {
		if th.ID == theirs {
			shared = th
		}
	}
	if shared.Title != "Desktop chat" || strings.Join(shared.profiles(s.Accounts), ",") != primary {
		t.Fatalf("unexpected desktop thread %+v", shared)
	}

	if err := s.adopt(shared); err != nil {
		t.Fatal(err)
	}
	src, _ := os.Stat(shared.Paths[primary])
	dst, err := os.Stat(strings.Replace(shared.Paths[primary], s.profile(primary), s.profile("work"), 1))
	if err != nil || !os.SameFile(src, dst) {
		t.Fatalf("thread not shared with selected profile: %v", err)
	}
	for _, th := range s.history() {
		if th.ID == theirs && len(th.Paths) != 2 {
			t.Fatalf("linked thread should be listed once with both profiles, got %+v", th)
		}
	}
	if err := s.adopt(shared); err != nil {
		t.Fatalf("adopting twice: %v", err)
	}
}

func TestResumeOnlyFromCurrentDirectory(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	a, b := filepath.Join(home, "A"), filepath.Join(home, "B")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(a)
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-4000-8000-000000000005"
	writeRollout(t, s.profile(primary), id, a, `"cli"`)
	if len(s.history()) != 1 {
		t.Fatal("missing conversation in A")
	}
	t.Chdir(b)
	s, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.history()) != 0 {
		t.Fatal("conversation from A listed in B")
	}
	if err := s.resume([]string{id}, nil); err == nil || !strings.Contains(err.Error(), "from this directory") {
		t.Fatalf("unexpected resume result: %v", err)
	}
}
