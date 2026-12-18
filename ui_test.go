package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestSpinner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out strings.Builder
		stop := animate(&out, "Checking")
		time.Sleep(100 * time.Millisecond)
		stop()
		if out.Len() != 0 {
			t.Fatal("fast operation flashed a spinner")
		}

		stop = animate(&out, "Checking")
		time.Sleep(300 * time.Millisecond)
		stop()
		stop()
		got := out.String()
		if strings.Count(got, "Checking") < 2 || !strings.HasSuffix(got, "\r          \r") {
			t.Fatalf("expected animated frames and cleanup, got %q", got)
		}
	})
}
