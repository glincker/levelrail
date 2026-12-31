package api

import "testing"

func TestLogQuerySpecAcceptsEverySearchSource(t *testing.T) {
	for _, src := range []string{"", logSourceApp, logSourceNode, logSourceHub, logSourceLAN} {
		s := logQuerySpec{Source: src}
		if err := s.validate(); err != nil {
			t.Errorf("source %q: %v", src, err)
		}
	}
}
