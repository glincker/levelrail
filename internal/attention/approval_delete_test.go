package attention

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestApprovalItems_NamesADeletion(t *testing.T) {
	items := approvalItems([]apiclient.DeployApprovalResource{
		{ServiceName: "web", Action: "delete_app", RequestedByName: "Sam"},
		{ServiceName: "api", Action: "deploy", Image: "api:2", RequestedByName: "Sam"},
	})
	if len(items) != 2 || items[0].Title != "Deletion of web awaits approval" || items[1].Title != "Deploy of api awaits approval" {
		t.Errorf("items = %+v", items)
	}
}
