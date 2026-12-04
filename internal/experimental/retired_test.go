package experimental

import "testing"

func TestRetiredDocumentDBKeyStaysAccepted(t *testing.T) {
	set, err := Parse("documentdb,dynamodb")
	if err != nil || !set[DynamoDB] || len(set) != 1 {
		t.Fatalf("set = %v err = %v", set, err)
	}
}
