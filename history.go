package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// savedThread is a chat from this project directory, found in any registered
// profile. One thread can live in several profiles after a fallback or an
// earlier cross-profile resume; Paths maps each holding profile to its file.
type savedThread struct {
	ID, Title string
	Updated   time.Time
	Paths     map[string]string
}

func (t savedThread) profiles(order []account) []string {
	var names []string
	for _, a := range order {
		if _, ok := t.Paths[a.Name]; ok {
			names = append(names, a.Name)
		}
	}
	return names
}

func samePath(a, b string) bool {
	if real, err := filepath.EvalSymlinks(a); err == nil {
		a = real
	}
	if real, err := filepath.EvalSymlinks(b); err == nil {
		b = real
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// sessionMeta reads the first line of a rollout, which names the thread, its
// working directory and whether a person started it.
func sessionMeta(path string) (id, cwd string, user bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, 8<<20)).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", "", false
	}
	var meta struct {
		Type    string
		Payload struct {
			ID, Cwd      string
			Source       json.RawMessage
			ThreadSource string `json:"thread_source"`
		}
	}
	if json.Unmarshal(line, &meta) != nil || meta.Type != "session_meta" {
		return "", "", false
	}
	p := meta.Payload
	// Subagent and review threads record an object as their source.
	user = (p.ThreadSource == "" || p.ThreadSource == "user") && !strings.HasPrefix(strings.TrimSpace(string(p.Source)), "{")
	return p.ID, p.Cwd, user
}

func threadNames(home string, names map[string]string, seen map[string]string) {
	f, err := os.Open(filepath.Join(home, "session_index.jsonl"))
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var entry struct {
			ID      string
			Name    string `json:"thread_name"`
			Updated string `json:"updated_at"`
		}
		if json.Unmarshal(scanner.Bytes(), &entry) == nil && entry.ID != "" && entry.Name != "" && entry.Updated >= seen[entry.ID] {
			names[entry.ID], seen[entry.ID] = entry.Name, entry.Updated
		}
	}
}

// history lists the threads started in the current directory across every
// registered profile, newest first.
func (s *state) history() []savedThread {
	byID := map[string]*savedThread{}
	names, seen := map[string]string{}, map[string]string{}
	for _, a := range s.Accounts {
		home := s.profile(a.Name)
		threadNames(home, names, seen)
		root := filepath.Join(home, "sessions")
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			match := rolloutName.FindStringSubmatch(filepath.ToSlash(rel))
			if match == nil {
				return nil
			}
			id, cwd, user := sessionMeta(path)
			if id != match[1] || !user || !samePath(cwd, s.project) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			t := byID[id]
			if t == nil {
				t = &savedThread{ID: id, Paths: map[string]string{}}
				byID[id] = t
			}
			t.Paths[a.Name] = path
			if info.ModTime().After(t.Updated) {
				t.Updated = info.ModTime()
			}
			return nil
		})
	}
	threads := make([]savedThread, 0, len(byID))
	for id, t := range byID {
		t.Title = names[id]
		threads = append(threads, *t)
	}
	slices.SortFunc(threads, func(a, b savedThread) int { return b.Updated.Compare(a.Updated) })
	return threads
}

// adopt makes a thread resumable from the selected profile by hard-linking its
// session file, the same way fallback shares a chat. The link persists.
func (s *state) adopt(t savedThread) error {
	if _, ok := t.Paths[s.Selected]; ok {
		return nil
	}
	for _, a := range s.Accounts {
		path, ok := t.Paths[a.Name]
		if !ok {
			continue
		}
		if _, err := (threadInfo{ID: t.ID, Path: path}).link(s.profile(a.Name), s.profile(s.Selected)); err != nil {
			return fmt.Errorf("share thread with %s: %w", s.Selected, err)
		}
		return nil
	}
	return errors.New("thread not found")
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

const pickerLimit = 30

func (s *state) resume(args []string, in *bufio.Scanner) error {
	threads := s.history()
	var chosen *savedThread
	if len(args) == 1 {
		i := slices.IndexFunc(threads, func(t savedThread) bool { return t.ID == args[0] })
		if i < 0 {
			return fmt.Errorf("no thread %s from this directory in any registered profile", args[0])
		}
		chosen = &threads[i]
	} else {
		if len(threads) == 0 {
			fmt.Println("No threads from this directory in any registered profile.")
			return nil
		}
		now := time.Now()
		fmt.Printf("Threads in %s\n", s.project)
		for i, t := range threads[:min(len(threads), pickerLimit)] {
			title := clean(t.Title)
			if title == "" {
				title = t.ID
			}
			fmt.Printf("%2d  %-9s %-20s %s\n", i+1, ago(now.Sub(t.Updated)), strings.Join(t.profiles(s.Accounts), ","), title)
		}
		if len(threads) > pickerLimit {
			fmt.Printf("%d older threads hidden · run cx resume THREAD_ID\n", len(threads)-pickerLimit)
		}
		if !terminal(os.Stdin) || !terminal(os.Stdout) {
			return nil
		}
		fmt.Print("Resume which thread? Enter a number, or press Enter to cancel: ")
		if !in.Scan() || strings.TrimSpace(in.Text()) == "" {
			return in.Err()
		}
		n, err := strconv.Atoi(strings.TrimSpace(in.Text()))
		if err != nil || n < 1 || n > min(len(threads), pickerLimit) {
			return errors.New("no such thread")
		}
		chosen = &threads[n-1]
	}
	name, err := s.chooseLaunchProfile(context.Background())
	if err != nil {
		return err
	}
	target := *s
	target.Selected = name
	if err := target.adopt(*chosen); err != nil {
		return err
	}
	return s.launchChat(name, "resume", chosen.ID)
}
