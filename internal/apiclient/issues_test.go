package apiclient

import "testing"

func TestConfirmPublicQueryOnlyWhenAccepted(t *testing.T) {
	if confirmPublicQuery(false) != "" || confirmPublicQuery(true) != "?confirm_public=true" {
		t.Fatal("the confirm flag must be sent only when accepted")
	}
}
