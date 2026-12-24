package webhook

import (
	"encoding/json"
	"errors"
	"net/http"
)

// CheckRerunEvent is a GitHub check_run or check_suite delivery.
type CheckRerunEvent struct {
	Action string
	// CheckRunID is set for check_run, 0 for a whole suite.
	CheckRunID   int64
	HeadSHA      string
	Sender       string
	SenderID     int64
	SenderType   string
	RepoFullName string
	// InstallationID is set on GitHub App deliveries only.
	InstallationID int64
}

// ErrCheckFieldsMissing is returned when a rerequest lacks a required field.
var ErrCheckFieldsMissing = errors.New("webhook: check payload missing required fields")

// IsCheckEvent reports a GitHub check_run or check_suite delivery.
func IsCheckEvent(header http.Header) bool {
	// ref: c96f10f9ea42
	e := header.Get(HeaderGitHubEvent)
	if e != "check_run" && e != "check_suite" {
		return false
	}
	return header.Get(HeaderGiteaEventType) == "" && header.Get(HeaderGitLabEvent) == "" && header.Get(HeaderBitbucketEventKey) == ""
}

type checkTarget struct {
	ID      int64  `json:"id"`
	HeadSHA string `json:"head_sha"`
}

// ParseCheckEvent decodes the payload. Only a rerequested action is validated.
func ParseCheckEvent(body []byte) (CheckRerunEvent, error) {
	var p struct {
		Action     string       `json:"action"`
		CheckRun   *checkTarget `json:"check_run"`
		CheckSuite *checkTarget `json:"check_suite"`
		Sender     struct {
			ID    int64  `json:"id"`
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"sender"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Installation struct {
			ID int64 `json:"id"`
		} `json:"installation"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return CheckRerunEvent{}, err
	}
	ev := CheckRerunEvent{Action: p.Action, Sender: p.Sender.Login, SenderID: p.Sender.ID, SenderType: p.Sender.Type, RepoFullName: p.Repository.FullName, InstallationID: p.Installation.ID}
	if ev.Action != "rerequested" {
		return ev, nil
	}
	switch {
	case p.CheckRun != nil:
		ev.CheckRunID, ev.HeadSHA = p.CheckRun.ID, p.CheckRun.HeadSHA
		if ev.CheckRunID <= 0 {
			return ev, ErrCheckFieldsMissing
		}
	case p.CheckSuite != nil:
		ev.HeadSHA = p.CheckSuite.HeadSHA
	}
	if ev.HeadSHA == "" || ev.Sender == "" || ev.RepoFullName == "" {
		return ev, ErrCheckFieldsMissing
	}
	return ev, nil
}
