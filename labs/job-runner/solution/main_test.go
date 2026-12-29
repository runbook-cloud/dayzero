package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestRunnerBoundedConcurrencyAndRetries(t *testing.T) {
	r := NewRunner(2, 4, 100*time.Millisecond, 2, 5*time.Millisecond)
	defer r.Drain()

	code, err := r.Enqueue(JobRequest{ID: "ok-retry", DurationMS: 10, FailAttempts: 1})
	if err != nil || code != http.StatusAccepted {
		t.Fatalf("enqueue ok-retry: code=%d err=%v", code, err)
	}
	code, err = r.Enqueue(JobRequest{ID: "timeout-dlq", DurationMS: 250, FailAttempts: 0})
	if err != nil || code != http.StatusAccepted {
		t.Fatalf("enqueue timeout-dlq: code=%d err=%v", code, err)
	}

	r.Drain()
	st := r.Stats()
	if st.Succeeded != 1 || st.DeadLetter != 1 {
		t.Fatalf("unexpected stats after drain: %+v", st)
	}
	if st.PeakInFlight > 2 {
		t.Fatalf("peak_in_flight %d exceeded worker limit 2", st.PeakInFlight)
	}
}

func TestRunnerBackpressureRejectsWhenFull(t *testing.T) {
	r := NewRunner(1, 1, 500*time.Millisecond, 0, 0)
	defer r.Drain()

	rejected := 0
	for i := range 10 {
		code, _ := r.Enqueue(JobRequest{ID: fmt.Sprintf("j-%d", i), DurationMS: 80})
		if code == http.StatusTooManyRequests {
			rejected++
		}
	}
	if rejected == 0 {
		t.Fatal("expected at least one 429 Too Many Requests under burst load")
	}
}
