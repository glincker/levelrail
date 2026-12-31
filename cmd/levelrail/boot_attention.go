package main

// startAttentionWarnings records server warnings and sends them where delivery settings say.
func (s *bootState) startAttentionWarnings() {
	// ref: 902c5dac53b0
	s.apiRouter.SetAttentionDelivery(s.pushSender, previewURL(s.db))
	s.apiRouter.RunAttentionSampler(s.ctx)
}
