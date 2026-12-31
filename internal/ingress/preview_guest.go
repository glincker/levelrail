package ingress

import "github.com/glincker/levelrail/internal/accesslog"

const previewGuestVar = "levelrail_preview_guest"

// accessHandlers is a host's sign-in chain: basic auth, the auth gate, then
// the app key. A guest link stands in for the first two only.
func accessHandlers(basic *BasicAuthAccount, gate, guest, appKey *AuthGate) ([]any, error) {
	var access []any
	if basic != nil {
		access = append(access, NewBasicAuthHandler(basic.Username, basic.Password))
	}
	if gate != nil {
		g := *gate
		if appKey != nil {
			// The sign-in service may be a third party, and the key is only for this server.
			g.withhold = appKey.DropHeaders
		}
		h, err := g.handlers()
		if err != nil {
			return nil, err
		}
		access = append(access, h...)
	}
	var keys []any
	if appKey != nil {
		h, err := appKey.handlers()
		if err != nil {
			return nil, err
		}
		keys = h
	}
	if guest == nil || len(access) == 0 {
		return append(access, keys...), nil
	}
	check, err := guest.handlers()
	if err != nil {
		return nil, err
	}
	// Only a passed check sets the variable, so anything else still meets the normal sign-in.
	passed := map[string]string{"handler": "vars", previewGuestVar: "1"}
	signIn := SubrouteHandler{Handler: "subroute", Routes: []Route{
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
	}}
	return append([]any{signIn}, keys...), nil
}
