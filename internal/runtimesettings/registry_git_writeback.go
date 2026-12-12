package runtimesettings

import (
	"errors"
	"strings"
)

// Keys for the git write-back bot identity and its caps.
const (
	KeyGitAuthorName        = "git.author_name"
	KeyGitAuthorEmail       = "git.author_email"
	KeyGitAuthorOverrides   = "git.author_overrides"
	KeyGitWritebackMaxFiles = "git.writeback_max_files"
	KeyGitWritebackMaxBytes = "git.writeback_max_file_bytes"
	KeyGitWritebackPrefix   = "git.writeback_branch_prefix"
)

func nonBlankCheck(canonical string) error {
	// ref: e3ab0be9f4eb
	if strings.TrimSpace(canonical) == "" {
		return errors.New("must not be empty")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyGitAuthorName, Category: CategoryDeploys, Kind: KindString, Default: "levelrail-bot",
		Env: "APP_GIT_AUTHOR_NAME", Apply: ApplyLive, CheckValue: nonBlankCheck,
		Title:       "Git commit author name",
		Description: "Name on commits Levelrail writes to a connected repository (bot identity). A per repo override in git.author_overrides wins.",
	})
	Register(Definition{
		Key: KeyGitAuthorEmail, Category: CategoryDeploys, Kind: KindString, Default: "levelrail-bot@users.noreply.github.com",
		Env: "APP_GIT_AUTHOR_EMAIL", Apply: ApplyLive, CheckValue: nonBlankCheck,
		Title:       "Git commit author email",
		Description: "Email on commits Levelrail writes to a connected repository. Use a noreply address so no mailbox is exposed.",
	})
	Register(Definition{
		Key: KeyGitAuthorOverrides, Category: CategoryDeploys, Kind: KindStringList, Default: "",
		Env: "APP_GIT_AUTHOR_OVERRIDES", Apply: ApplyLive,
		Title:       "Git author per repository",
		Description: "One entry per repository, in the form owner/repo=Name <email>. The matching entry replaces the default author for commits to that repository.",
	})
	Register(Definition{
		Key: KeyGitWritebackMaxFiles, Category: CategoryDeploys, Kind: KindInt, Default: "20",
		Env: "APP_GIT_WRITEBACK_MAX_FILES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "Git write-back files per commit",
		Description: "The most files one write-back commit may change.",
	})
	Register(Definition{
		Key: KeyGitWritebackMaxBytes, Category: CategoryDeploys, Kind: KindInt, Default: "524288",
		Env: "APP_GIT_WRITEBACK_MAX_FILE_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1024, 8388608),
		Title:       "Git write-back largest file (bytes)",
		Description: "The largest single file a write-back commit may add or change.",
	})
	Register(Definition{
		Key: KeyGitWritebackPrefix, Category: CategoryDeploys, Kind: KindString, Default: "levelrail/",
		Env: "APP_GIT_WRITEBACK_BRANCH_PREFIX", Apply: ApplyLive,
		Title:       "Git write-back branch prefix",
		Description: "Branches Levelrail creates for write-back start with this prefix, so they are easy to find and never collide with the default branch. May be empty.",
	})
}
