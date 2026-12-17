package core

import "testing"

func TestLogPanicKeepsGoing(t *testing.T) {
	done := make(chan bool)
	go func() {
		defer func() { done <- true }()
		defer LogPanic("a test")
		var m map[string]int
		m["x"] = 1
	}()
	<-done
	if o := safeParse("a/b.md", []byte("# Title\n")); o.Title != "Title" {
		t.Errorf("safeParse = %+v", o)
	}
}
