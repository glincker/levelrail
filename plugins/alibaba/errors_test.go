package main

import (
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFailNamesMissingPermission(t *testing.T) {
	c := creds{AccessKeyID: goodID, AccessKeySecret: goodSecret}
	noPerm := `{"Code":"NoPermission","Message":"You are not authorized to perform ecs:RunInstances on resource acs:ecs:cn-hangzhou:1234567890123456:instance/*.","RequestId":"R1"}`
	cases := []struct {
		name, body string
		http       int
		code       codes.Code
		want       []string
		notWant    []string
	}{
		{"nopermission", noPerm, 403, codes.PermissionDenied,
			[]string{"NoPermission", "ecs:RunInstances", "on instance", "AliyunECSFullAccess"}, []string{"1234567890123456"}},
		{"forbidden ram no action", `{"Code":"Forbidden.RAM","Message":"User not authorized to operate on the specified resource."}`, 403, codes.PermissionDenied,
			[]string{"Forbidden.RAM", "lacks the permission"}, []string{"AliyunECS"}},
		{"unknown service", `{"Code":"Forbidden.RAM","Message":"not allowed fooservice:DoThing"}`, 403, codes.PermissionDenied,
			[]string{"fooservice:DoThing", "Grant fooservice:DoThing"}, nil},
		{"key id in body", fmt.Sprintf(`{"Code":"NoPermission","Message":"key %s lacks vpc:CreateVpc secret %s"}`, goodID, goodSecret), 403, codes.PermissionDenied,
			[]string{"vpc:CreateVpc"}, []string{goodID, goodSecret}},
		{"long message capped", `{"Code":"NoPermission","Message":"ecs:RunInstances ` + strings.Repeat("x", 500) + `"}`, 403, codes.PermissionDenied,
			[]string{"ecs:RunInstances"}, nil},
		{"invalid key", `{"Code":"InvalidAccessKeyId.NotFound","Message":"Specified access key is not found."}`, 404, codes.Unauthenticated,
			[]string{"rejected the credential"}, nil},
		{"signature", `{"Code":"SignatureDoesNotMatch","Message":"mismatch"}`, 400, codes.Unauthenticated, nil, nil},
		{"throttling", `{"Code":"Throttling.User","Message":"Request was denied due to user flow control."}`, 400, codes.ResourceExhausted, nil, nil},
		{"garbage", `<html>nope</html>`, 403, codes.PermissionDenied, []string{"lacks the permission"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := fail(c, reply{code: tc.http, body: []byte(tc.body)})
			got := status.Convert(err).Message()
			if status.Code(err) != tc.code {
				t.Fatalf("code %v want %v: %s", status.Code(err), tc.code, got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in %q", w, got)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(got, w) {
					t.Errorf("leaked %q in %q", w, got)
				}
			}
			if tc.code == codes.PermissionDenied && len([]rune(got)) > permissionCap {
				t.Errorf("not capped: %d", len([]rune(got)))
			}
		})
	}
}
