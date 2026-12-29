package leakcheck

import (
	"testing"
	"time"
)

func block() {
	ch := make(chan struct{})
	go func() { <-ch }()
}

func TestLeakedSeesAnUnreachableBlock(t *testing.T) {
	before, _ := Leaked()
	block()
	deadline := time.Now().Add(5 * time.Second)
	for {
		after, _ := Leaked()
		if after > before {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the leak was not detected")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
