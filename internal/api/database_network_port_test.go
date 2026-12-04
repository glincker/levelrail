package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseClientPort(t *testing.T) {
	cases := []struct {
		engine string
		tls    bool
		want   int
	}{
		{store.EngineRedis, false, 6379},
		{store.EngineRedis, true, 6380},
		{store.EngineValkey, true, 6380},
		{store.EnginePostgres, true, 5432},
		{store.EngineMySQL, true, 3306},
	}
	for _, c := range cases {
		if got := databaseClientPort(c.engine, c.tls); got != c.want {
			t.Errorf("databaseClientPort(%s, %v) = %d, want %d", c.engine, c.tls, got, c.want)
		}
	}
}
