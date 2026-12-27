package docker

import (
	"context"
	"testing"
)

func TestIsRootUser(t *testing.T) {
	tests := []struct {
		user string
		want bool
	}{
		{"", true}, {"0", true}, {"root", true}, {"0:0", true}, {"root:wheel", true},
		{"101", false}, {"node", false}, {"1000:1000", false},
	}
	for _, tt := range tests {
		if got := isRootUser(tt.user); got != tt.want {
			t.Errorf("isRootUser(%q) = %v, want %v", tt.user, got, tt.want)
		}
	}
}

func TestLookupPasswdAndGroup(t *testing.T) {
	passwd := []byte("root:x:0:0:root:/root:/bin/sh\nnginx:x:101:102:nginx:/var/cache/nginx:/sbin/nologin\n")
	groups := []byte("root:x:0:\nstaff:x:50:\n")

	if uid, gid, ok := lookupPasswd(passwd, "nginx"); !ok || uid != 101 || gid != 102 {
		t.Errorf("lookupPasswd(nginx) = %d,%d,%v, want 101,102,true", uid, gid, ok)
	}
	if _, _, ok := lookupPasswd(passwd, "ghost"); ok {
		t.Error("lookupPasswd(ghost) found a user that is not there")
	}
	if gid, ok := lookupGroup(groups, "staff"); !ok || gid != 50 {
		t.Errorf("lookupGroup(staff) = %d,%v, want 50,true", gid, ok)
	}
}

func TestResolveImageUser_NumericGroupZero(t *testing.T) {
	uid, gid, err := (&Client{}).resolveImageUser(context.Background(), "", "1000:0")
	if err != nil || uid != 1000 || gid != 0 {
		t.Fatalf("resolveImageUser(1000:0) = %d,%d,%v, want 1000,0,nil", uid, gid, err)
	}
	if _, _, err := (&Client{}).resolveImageUser(context.Background(), "", "1000:-1"); err == nil {
		t.Fatal("a negative group must still be refused")
	}
}
