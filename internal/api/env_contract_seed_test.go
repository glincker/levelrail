package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/envcontract"
)

func TestEnvContractSeedRulesFromRequiredRefs(t *testing.T) {
	f, err := compose.Parse([]byte("services:\n  web:\n    image: x:1\n    environment:\n      DB_PASSWORD: ${DB_PW:?set it}\n      MODE: fixed\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := envContractSeedRules("blog", f, envContractSeedSource("ghost"))
	rules := got["blog-web"]
	if len(rules) != 1 || rules[0].Key != "DB_PASSWORD" || !rules[0].Required || rules[0].Source != "template" {
		t.Fatalf("rules = %+v", got)
	}
}

func TestWithWantedKeysSkipsOptionalAndDeclared(t *testing.T) {
	rules := withWantedKeys([]envcontract.Rule{{Key: "A", Required: true}}, []envContractWantedKey{{Key: "A"}, {Key: "B"}, {Key: "C", Optional: true}})
	if len(rules) != 2 || rules[1].Key != "B" {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestRedactEnvContractViolationsKeepsPresenceOnly(t *testing.T) {
	v := []envcontract.Violation{
		{Key: "ASKED", Kind: envcontract.KindMissing},
		{Key: "OTHER", Kind: envcontract.KindEmpty},
		{Key: "MODE", Kind: envcontract.KindMalformed, Reason: "value is not one of the allowed options: a, b"},
	}
	got := redactEnvContractViolations(v, []envContractWantedKey{{Key: "ASKED"}})
	if len(got) != 2 || got[0].Key != "ASKED" || got[1].Key != "" || got[1].Kind != envcontract.KindEmpty {
		t.Fatalf("got %+v", got)
	}
}
