package gitlabapp

import (
	"context"
	"fmt"
	"net/http"
)

// AccessLevelDeveloper is the lowest GitLab role that may push to a project.
const AccessLevelDeveloper = 30

// Member is a user's effective membership of a project, inherited roles included.
type Member struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	State       string `json:"state"`
	AccessLevel int    `json:"access_level"`
}

// GetProjectMember reads userID's effective membership of projectPath. A user
// who is not a member comes back as an error.
func (c *Client) GetProjectMember(ctx context.Context, instanceURL, accessToken, projectPath string, userID int64) (Member, error) {
	var out Member
	u := fmt.Sprintf("%s/projects/%s/members/all/%d", apiBaseURL(instanceURL), encodedProjectID(projectPath), userID)
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &out); err != nil {
		return Member{}, err
	}
	return out, nil
}

// MergeRequest is the part of a merge request comment commands need.
type MergeRequest struct {
	IID             int    `json:"iid"`
	State           string `json:"state"`
	SourceBranch    string `json:"source_branch"`
	TargetBranch    string `json:"target_branch"`
	SHA             string `json:"sha"`
	SourceProjectID int64  `json:"source_project_id"`
	TargetProjectID int64  `json:"target_project_id"`
}

// GetMergeRequest reads merge request mrIID of projectPath. A deleted source
// project comes back as SourceProjectID 0.
func (c *Client) GetMergeRequest(ctx context.Context, instanceURL, accessToken, projectPath string, mrIID int) (MergeRequest, error) {
	var out MergeRequest
	u := fmt.Sprintf("%s/projects/%s/merge_requests/%d", apiBaseURL(instanceURL), encodedProjectID(projectPath), mrIID)
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &out); err != nil {
		return MergeRequest{}, err
	}
	return out, nil
}
