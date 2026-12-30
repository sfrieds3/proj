package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// repos is the optional CLI that syncs checkouts. proj only runs it, and only
// its list and status commands.
type repos struct {
	path  string
	names map[string]string // resolved local path -> repos name
}

type syncStatus struct {
	State  string `json:"state"` // in_sync, pending, blocked or not_managed
	Reason string `json:"reason,omitempty"`
}

func (s syncStatus) String() string {
	text := strings.ReplaceAll(s.State, "_", " ")
	if s.Reason != "" {
		text += ": " + s.Reason
	}
	return text
}

type reposRepo struct {
	Name     string        `json:"name"`
	Local    string        `json:"local"`
	State    string        `json:"state"`
	Blockers []string      `json:"blockers"`
	Branches []reposBranch `json:"branches"`
}

type reposBranch struct {
	Name      string   `json:"name"`
	Blockers  []string `json:"blockers"`
	Checkouts []struct {
		Name   string `json:"name"`
		Ahead  int    `json:"ahead"`
		Behind int    `json:"behind"`
		Dirty  bool   `json:"dirty"`
		Error  string `json:"error"`
	} `json:"checkouts"`
}

func openRepos() (*repos, error) {
	path, err := exec.LookPath("repos")
	if err != nil {
		return nil, errors.New("--sync needs the repos CLI, which is not on PATH")
	}
	r := &repos{path: path, names: map[string]string{}}
	list, err := r.run("list", "--json")
	if err != nil {
		return nil, err
	}
	for _, repo := range list {
		r.names[resolved(repo.Local)] = repo.Name
	}
	return r, nil
}

// run decodes the JSON repos prints. It exits 1 for some states while still
// printing them, so valid JSON wins over the exit code.
func (r *repos) run(args ...string) ([]reposRepo, error) {
	out, err := exec.Command(r.path, args...).Output()
	var list []reposRepo
	if json.Unmarshal(out, &list) == nil {
		return list, nil
	}
	command := "repos " + strings.Join(args, " ")
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// An older repos rejects the flag, or for list just prints its usage.
		if stderr := string(exit.Stderr); strings.Contains(stderr, "not defined: -json") || strings.Contains(stderr, "Usage:") {
			return nil, fmt.Errorf("--sync needs a newer repos: %s has no --json", r.path)
		}
		if line := firstLine(exit.Stderr); line != "" {
			return nil, fmt.Errorf("%s: %s", command, line)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command, err)
	}
	return nil, fmt.Errorf("%s did not print the expected JSON; is repos up to date?", command)
}

// status asks only about the repos at paths, so others are never probed. The
// calls run together, as each one waits on the network.
func (r *repos) status(paths []string) []*syncStatus {
	statuses := make([]*syncStatus, len(paths))
	asked := map[string]func() *syncStatus{}
	slots := make(chan struct{}, 6)
	var group sync.WaitGroup
	for i, path := range paths {
		name, ok := r.names[resolved(path)]
		if !ok {
			statuses[i] = &syncStatus{State: "not_managed"}
			continue
		}
		if asked[name] == nil {
			asked[name] = sync.OnceValue(func() *syncStatus {
				slots <- struct{}{}
				defer func() { <-slots }()
				return r.query(name)
			})
		}
		ask := asked[name]
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[i] = ask()
		}()
	}
	group.Wait()
	return statuses
}

func (r *repos) query(name string) *syncStatus {
	s := &syncStatus{State: "blocked", Reason: "repos did not report it"}
	list, err := r.run("status", name, "--json")
	if err != nil {
		s.Reason = short(err.Error())
	}
	for _, repo := range list {
		if repo.Name != name {
			continue
		}
		switch repo.State {
		case "in_sync":
			s = &syncStatus{State: repo.State}
		case "pending", "blocked":
			s = &syncStatus{State: repo.State, Reason: reason(repo)}
		default:
			s.Reason = short(fmt.Sprintf("unknown state %q", repo.State))
		}
	}
	return s
}

// reason is the first thing wrong, preferring blockers and probe errors to
// commit counts, with a tally of the rest.
func reason(repo reposRepo) string {
	problems := append([]string{}, repo.Blockers...)
	var counts []string
	for _, branch := range repo.Branches {
		for _, blocker := range branch.Blockers {
			problems = append(problems, branch.Name+": "+blocker)
		}
		for _, c := range branch.Checkouts {
			if c.Error != "" {
				problems = append(problems, c.Name+": "+c.Error)
			}
			at := branch.Name + " " + c.Name
			if c.Ahead > 0 {
				counts = append(counts, fmt.Sprintf("%s ahead %d", at, c.Ahead))
			}
			if c.Behind > 0 {
				counts = append(counts, fmt.Sprintf("%s behind %d", at, c.Behind))
			}
		}
	}
	all := append(problems, counts...)
	if len(all) == 0 {
		return ""
	}
	text := short(all[0])
	if len(all) > 1 {
		text += fmt.Sprintf(" (+%d more)", len(all)-1)
	}
	return text
}

// short fits a message on one line of a table.
func short(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return string(runes)
}
