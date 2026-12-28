package api

// holdRedeem is held from claiming a code until its token is stored, so a revoke sweep
// sees every token. Use as: defer rt.holdRedeem()()
func (rt *Router) holdRedeem() (release func()) {
	// ref: b8d778ef0443
	rt.agentSignIn.redeemMu.RLock()
	return rt.agentSignIn.redeemMu.RUnlock
}

// awaitRedeems returns once redemptions already in flight have stored their tokens.
// Call it after the account state changed and before listing tokens to revoke.
func (rt *Router) awaitRedeems() {
	rt.agentSignIn.redeemMu.Lock()
	defer rt.agentSignIn.redeemMu.Unlock()
}
