package database

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCheckSeriesUpgrade(t *testing.T) {
	const my, ma = store.EngineMySQL, store.EngineMariaDB
	tests := []struct{ engine, from, to, want string }{
		{my, "8.0", "8.4", ""},
		{my, "8.0.43", "8.4.6", ""},
		{my, "8.4", "9.1", ""},
		{my, "8", "8.4", ""}, // floating: the runner repeats this with the server's version
		{ma, "10.11", "11.4", ""},
		{ma, "10.6.23", "11.8", ""},
		{ma, "10.11.14-MariaDB-ubu2204", "11.4", ""},
		{my, "8.4", "8.0", "downgrading"},
		{ma, "11.4", "10.11", "downgrading"},
		{ma, "11", "10.11", "downgrading"},
		{my, "8.4.3", "8.4.6", "unchanged"},
		{my, "8.0", "9.1", "8.4 first"},
		{my, "5.7", "8.4", "not supported here"},
		{my, "8.4", "10.0", "known upgrade path"},
		{my, "8.0", "8", "does not name a release series"},
		{my, "latest", "8.4", "cannot compare"},
		{ma, "11.4", "12.0-rc", "prerelease"},
	}
	for _, tt := range tests {
		got := ""
		if err := CheckSeriesUpgrade(tt.engine, tt.from, tt.to); err != nil {
			got = err.Error()
		}
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s %s to %s: %q, want to contain %q", tt.engine, tt.from, tt.to, got, tt.want)
		}
	}
}

func TestCheckSameSeries(t *testing.T) {
	for _, tt := range [][3]string{{store.EngineMySQL, "8.0", "8.4"}, {store.EngineMariaDB, "11.4", "11.8"}, {store.EngineMariaDB, "10.11", "10.6"}} {
		if err := CheckSameSeries(tt[0], tt[1], tt[2]); err == nil || !strings.Contains(err.Error(), "guarded major upgrade") {
			t.Errorf("%v: error = %v, want a pointer to the guarded upgrade", tt, err)
		}
	}
	if err := CheckSameSeries(store.EngineMySQL, "8.4.5", "8.4.6"); err != nil {
		t.Errorf("patch change refused: %v", err)
	}
}
