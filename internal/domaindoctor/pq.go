package domaindoctor

import (
	"context"
	"crypto/tls"
)

// IDPostQuantum reports which key exchange HTTPS negotiated.
const IDPostQuantum = "tls.post_quantum"

func hybridGroup(g tls.CurveID) bool {
	// ref: 18f8956028ec
	switch g {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return true
	}
	return false
}

// checkPostQuantum is informational and never fails. An unknown group reports nothing.
func (rn *run) checkPostQuantum(context.Context) Check {
	if rn.tls == nil || rn.tls.Group == 0 {
		return Check{}
	}
	c := Check{ID: IDPostQuantum, State: StatePass, Tier: TierHygiene}
	if hybridGroup(rn.tls.Group) {
		c.Title = "Post-quantum key exchange is used"
		c.Detail = "negotiated " + rn.tls.Group.String()
		return c
	}
	c.Title = "Key exchange is classic, not post-quantum"
	c.Detail = "negotiated " + rn.tls.Group.String() + "; a proxy or load balancer in front may not offer a hybrid group"
	return c
}
