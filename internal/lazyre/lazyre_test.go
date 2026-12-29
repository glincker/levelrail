package lazyre

import (
	"sync"
	"testing"
)

func TestCompilesOnceAcrossGoroutines(t *testing.T) {
	re := New(`^a+$`)
	if re.re != nil {
		t.Fatal("compiled before first use")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !re.MatchString("aaa") {
				t.Error("want a match")
			}
		}()
	}
	wg.Wait()
	first := re.re
	re.MatchString("b")
	if re.re != first {
		t.Fatal("compiled again")
	}
}

func TestBadPatternPanicsOnUse(t *testing.T) {
	re := New(`(`)
	defer func() {
		if recover() == nil {
			t.Fatal("want a panic")
		}
	}()
	re.MatchString("x")
}
