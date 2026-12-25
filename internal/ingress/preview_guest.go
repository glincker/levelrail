package ingress

import "github.com/glincker/levelrail/internal/accesslog"

const previewGuestVar = "levelrail_preview_guest"

// accessHandlers is a host's sign-in chain: basic auth, then the auth gate.
func accessHandlers(basic *BasicAuthAccount, gate, guest *AuthGate) ([]any, error) {
	var access []any
	if basic != nil {
		access = append(access, NewBasicAuthHandler(basic.Username, basic.Password))
	}
	if gate != nil {
		h, err := gate.handlers()
		if err != nil {
			return nil, err
		}
		access = append(access, h...)
	}
	if guest == nil || len(access) == 0 {
		return access, nil
	}
	check, err := guest.handlers()
	if err != nil {
		return nil, err
	}
	// Only a passed check sets the variable, so anything else still meets the normal sign-in.
	passed := map[string]string{"handler": "vars", previewGuestVar: "1"}
	return []any{SubrouteHandler{Handler: "subroute", Routes: []Route{
		{
			Match: []Matcher{
				{Path: []string{accesslog.GuestLinkPathPrefix + "*"}},
				{Header: map[string][]string{"Cookie": {"*gate_guest=*"}}},
			},
			Handle: append(check, passed),
		},
		{
			Match:  []Matcher{{Not: []Matcher{{Vars: map[string][]string{previewGuestVar: {"1"}}}}}},
			Handle: access,
		},
	}}}, nil
}
