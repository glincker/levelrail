package ups

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ups/upsdtest"
)

func TestRead(t *testing.T) {
	srv := upsdtest.New(t)
	target := Target{Address: srv.Addr(), UPS: "ups", Timeout: time.Second}

	srv.Set("OB LB", 12)
	got, err := Read(context.Background(), target)
	if err != nil || !got.OnBattery || !got.Low || got.ChargePercent == nil || *got.ChargePercent != 12 {
		t.Fatalf("on battery reading = %+v, %v", got, err)
	}

	srv.Set("WAIT", 50)
	if _, err := Read(context.Background(), target); err == nil {
		t.Fatal("a status without OL or OB must be an error")
	}

	srv.RequirePassword("secret")
	srv.Set("OL", 100)
	target.Username, target.Password = "mon", "wrong"
	if _, err := Read(context.Background(), target); err == nil {
		t.Fatal("wrong password must be an error")
	}
	target.Password = "secret"
	if _, err := Read(context.Background(), target); err != nil {
		t.Fatalf("right password: %v", err)
	}
}
