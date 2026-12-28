package gitprovider

// CreatedIssue is the part of a new issue's answer that GitHub and Gitea share.
type CreatedIssue struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
}

// ref: 19615d7da16f
