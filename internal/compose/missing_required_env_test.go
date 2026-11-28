package compose

import "testing"

func TestRequiredEnvKeysNamesOnly(t *testing.T) {
	f, err := Parse([]byte("services:\n  web:\n    image: x:1\n    environment:\n      DB_PASSWORD: ${DB_PW:?set it}\n      MODE: fixed\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := RequiredEnvKeys(f)
	if len(got["web"]) != 1 || got["web"][0] != "DB_PASSWORD" {
		t.Fatalf("got %v", got)
	}
}
