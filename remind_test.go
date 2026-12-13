package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeClock makes timeNow return *now for the rest of the test.
func fakeClock(t *testing.T, now *time.Time) {
	t.Helper()
	old := timeNow
	timeNow = func() time.Time { return *now }
	t.Cleanup(func() { timeNow = old })
}

func TestWordStillThereIsAlertedAgainAfterADay(t *testing.T) {
	body := "<p>Sydney Harbour Bridge cruise</p>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
	defer srv.Close()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.Local)
	fakeClock(t, &now)

	cfg := &Config{Pages: []Page{{URL: srv.URL, Words: []string{"bridge"}}}}
	st := &State{Found: map[string]bool{}, Failures: map[string]int{}}
	var alerts []string
	failSend := false
	alert := func(title, msg, link string) (int, error) {
		if failSend {
			return 0, errors.New("offline")
		}
		alerts = append(alerts, msg)
		return 1, nil
	}

	runCheck(cfg, st, alert) // first seen: alert
	for i := 0; i < 6*24-1; i++ {
		now = now.Add(10 * time.Minute) // every 10 minutes, just under a day
		runCheck(cfg, st, alert)
	}
	if len(alerts) != 1 {
		t.Fatalf("expected one alert during the first day, got %d", len(alerts))
	}

	now = now.Add(10 * time.Minute) // a day after the first alert
	report := runCheck(cfg, st, alert)
	if len(alerts) != 2 || !strings.Contains(alerts[1], `"bridge"`) {
		t.Fatalf("expected a second alert after a day, got %v", alerts)
	}
	if !strings.Contains(report[0], "a day or more since the last alert") {
		t.Errorf("report should say why it alerted again: %q", report)
	}

	now = now.Add(10 * time.Minute)
	runCheck(cfg, st, alert)
	if len(alerts) != 2 {
		t.Fatalf("the day should start again after the reminder, got %d alerts", len(alerts))
	}

	// A reminder that can't be sent is retried at the next check.
	now = now.Add(remindAfter)
	failSend = true
	runCheck(cfg, st, alert)
	failSend = false
	now = now.Add(10 * time.Minute)
	runCheck(cfg, st, alert)
	if len(alerts) != 3 {
		t.Fatalf("a failed reminder should be retried, got %d alerts", len(alerts))
	}
}

func TestReminderClockSurvivesAFailedCheck(t *testing.T) {
	body, status := "<p>bridge</p>", 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.Local)
	fakeClock(t, &now)

	cfg := &Config{Pages: []Page{{URL: srv.URL, Words: []string{"bridge"}}}}
	st := &State{Found: map[string]bool{}, Failures: map[string]int{}}
	n := 0
	alert := func(title, msg, link string) (int, error) { n++; return 1, nil }

	runCheck(cfg, st, alert)
	status = 500
	now = now.Add(time.Hour)
	runCheck(cfg, st, alert) // site down: remember when we last alerted
	status = 200
	now = now.Add(time.Hour)
	runCheck(cfg, st, alert)
	if n != 1 {
		t.Fatalf("a failed check must not cause another alert, got %d", n)
	}
}

func TestSkippedAtSetupWaitsADay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "bridge") }))
	defer srv.Close()
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.Local)
	fakeClock(t, &now)

	cfg := &Config{Pages: []Page{{URL: srv.URL, Words: []string{"bridge"}}}}
	st := &State{Failures: map[string]int{}}
	st.remember(stateKey(srv.URL, "bridge"), now) // "Send an alert about these right away?" No
	n := 0
	alert := func(title, msg, link string) (int, error) { n++; return 1, nil }

	runCheck(cfg, st, alert)
	if n != 0 {
		t.Fatal("a word the user chose not to be alerted about at setup should not alert straight away")
	}
	now = now.Add(remindAfter)
	runCheck(cfg, st, alert)
	if n != 1 {
		t.Fatal("it should be alerted about a day later if still there")
	}
}
