package main

import (
	"fmt"
	"os"

	"github.com/goccy/go-json"
)

type githubEvent struct {
	SHA     string `json:"sha"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Forced  bool   `json:"forced"`
	Deleted bool   `json:"deleted"`
	Ref     string `json:"ref"`
	Action  string `json:"action"`
	Comment *struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
	} `json:"comment"`
	Issue *struct {
		Number int `json:"number"`
	} `json:"issue"`
	WorkflowRun *struct {
		ID         int64  `json:"id"`
		RunAttempt int    `json:"run_attempt"`
		Conclusion string `json:"conclusion"`
		HeadBranch string `json:"head_branch"`
		HeadSHA    string `json:"head_sha"`
	} `json:"workflow_run"`
}

func loadGitHubEvent() (githubEvent, error) {
	path := os.Getenv("GITHUB_EVENT_PATH")
	if path == "" {
		return githubEvent{}, nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: GITHUB_EVENT_PATH is set by GitHub Actions runner
	if err != nil {
		return githubEvent{}, fmt.Errorf("read GITHUB_EVENT_PATH: %w", err)
	}
	if len(raw) == 0 {
		return githubEvent{}, nil
	}
	var ev githubEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return githubEvent{}, fmt.Errorf("parse GITHUB_EVENT_PATH: %w", err)
	}
	return ev, nil
}
