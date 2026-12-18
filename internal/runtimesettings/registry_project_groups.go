package runtimesettings

// Caps on the shared folders (groups) of apps and databases inside a project.
const (
	KeyProjectGroupsMax          = "projects.groups_max"
	KeyProjectGroupNameMaxLength = "projects.group_name_max_length"
	KeyProjectGroupMembersMax    = "projects.group_members_max"
)

func init() {
	// ref: 0266c6539a8e
	registerLimit(Definition{
		Key: KeyProjectGroupsMax, Category: CategoryRetention, Default: "50", Env: "LEVELRAIL_PROJECT_GROUPS_MAX", Apply: ApplyLive,
		Title:       "Projects: groups per project",
		Description: "Most groups (folders of apps and databases) one project may hold, from 1 to 500. Creating one past the cap is refused with HTTP 409. The next create uses a changed value.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyProjectGroupNameMaxLength, Category: CategoryRetention, Default: "64", Env: "LEVELRAIL_PROJECT_GROUP_NAME_MAX_LENGTH", Apply: ApplyLive,
		Title:       "Projects: group name length",
		Description: "Longest group name in characters, from 8 to 128. A longer name is refused with HTTP 400. The next save uses a changed value.",
	}, 8, 128)
	registerLimit(Definition{
		Key: KeyProjectGroupMembersMax, Category: CategoryRetention, Default: "200", Env: "LEVELRAIL_PROJECT_GROUP_MEMBERS_MAX", Apply: ApplyLive,
		Title:       "Projects: apps and databases per group",
		Description: "Most apps and databases one group may hold, from 1 to 2000. A longer member list is refused with HTTP 400. The next save uses a changed value.",
	}, 1, 2000)
}
