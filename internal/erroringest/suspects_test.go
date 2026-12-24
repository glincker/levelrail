package erroringest

import (
	"reflect"
	"testing"
)

func TestStackFilesAndMatchFiles(t *testing.T) {
	no := false
	stack := StackFiles([]Exception{{Frames: []Frame{
		{Filename: "/app/main.py"},
		{Filename: "webpack://web/./src/cart/total.ts?ab12"},
		{Filename: "node_modules/react/index.js"},
		{Filename: "src/lib/skip.ts", InApp: &no},
		{Filename: "Checkout.java", Module: "com.acme.Checkout"},
		{Filename: `C:\srv\api\orders.cs`},
	}}})
	want := []string{"srv/api/orders.cs", "com/acme/Checkout.java", "src/cart/total.ts", "app/main.py"}
	if !reflect.DeepEqual(stack, want) {
		t.Fatalf("stack = %v, want %v", stack, want)
	}
	got := MatchFiles(stack, []string{
		"main.py", "tools/main.py", "web/src/cart/total.ts", "src/other/total.ts", "java/com/acme/Checkout.java", "README.md",
	})
	if want := []string{"main.py", "web/src/cart/total.ts", "java/com/acme/Checkout.java"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("match = %v, want %v", got, want)
	}
}
