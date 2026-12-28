package main

import (
	"context"
	"errors"
	"log/slog"
)

// startAttentionWarnings records server warnings and sends them where delivery settings say.
func (s *bootState) startAttentionWarnings() {
	// ref: 902c5dac53b0
	s.apiRouter.SetAttentionDelivery(s.pushSender, previewURL(s.db))
	go func() {
		if err := s.apiRouter.RunAttentionSampler(s.ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.logger.Error("server warning sampler stopped", slog.String("error", err.Error()))
		}
	}()
}
