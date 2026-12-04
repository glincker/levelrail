package main

import "testing"

func TestMaskingRuleFlag(t *testing.T) {
	var f maskingRuleFlags
	for _, s := range []string{"users.email=fake_email", "app.users.note=fixed:a=b:c"} {
		if err := f.Set(s); err != nil {
			t.Fatal(err)
		}
	}
	if f[0].Schema != "" || f[0].Table != "users" || f[0].Transform != "fake_email" || f[1].Schema != "app" || f[1].Value != "a=b:c" {
		t.Fatalf("rules = %+v", f)
	}
	for _, s := range []string{"email=null", "a.b", "a.b.c.d=null"} {
		if err := f.Set(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}
