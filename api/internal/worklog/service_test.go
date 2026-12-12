package worklog

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dhoinka/clock-in/api-go/internal/db"
	"github.com/dhoinka/clock-in/api-go/internal/events"
	"github.com/dhoinka/clock-in/api-go/internal/httpapi"
	"github.com/dhoinka/clock-in/api-go/internal/settings"
	"github.com/dhoinka/clock-in/api-go/internal/testsupport"
)

func TestFailedCommitRestoresWorklog(t *testing.T) {
	ctx := t.Context()
	pool := testsupport.Postgres(t)
	q := db.NewStore(pool)
	if err := q.EnsureSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	api := httpapi.New(time.UTC)
	now := fixedTime(t, "2026-09-08T12:00:00Z")
	Register(api, NewService(q, func() time.Time { return now }))
	events.Register(api, events.NewService(q))
	settings.Register(api, settings.NewService(q))
	putDay(t, api, "2026-09-07", `[{"type":"standard","start":"2026-09-07T08:00","end":"2026-09-07T13:00"}]`)
	expectCheckpoint(t, q, "2026-09-08", -3*time.Hour)
	entries := call(t, api, http.MethodGet, "/entries", "", http.StatusOK)
	original := call(t, api, http.MethodGet, "/settings", "", http.StatusOK)

	// Fail only at commit, after the mutation and all balance writes have run.
	_, err := pool.Exec(ctx, `CREATE FUNCTION fail_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'test commit failure'; END; $$;
 CREATE CONSTRAINT TRIGGER fail_checkpoint AFTER UPDATE ON snapshot
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_checkpoint();`)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ method, path, body string }{
		{http.MethodPut, "/entries", `{"date":"2026-09-07","entries":[]}`},
		{http.MethodPost, "/status", ""},
		{http.MethodDelete, "/workdays", ""},
		{http.MethodPost, "/events", `{"title":"Leave","type":"vacation","start":"2026-09-07","end":"2026-09-07","allDay":true}`},
		{http.MethodPut, "/settings", `{"workingHours":"7h","breakTime":"30m","workingDays":31}`},
	} {
		t.Run(test.path, func(t *testing.T) {
			call(t, api, test.method, test.path, test.body, http.StatusInternalServerError)
			expectCheckpoint(t, q, "2026-09-08", -3*time.Hour)
			if got := call(t, api, http.MethodGet, "/entries", "", http.StatusOK); got != entries {
				t.Fatalf("entries changed: %s", got)
			}
			if got := call(t, api, http.MethodGet, "/settings", "", http.StatusOK); got != original {
				t.Fatalf("settings changed: %s", got)
			}
			if got, err := q.ListEvents(ctx); err != nil || len(got) != 0 {
				t.Fatalf("events changed: %v %v", got, err)
			}
		})
	}
}

func TestOnlyOneCorrectionPerDay(t *testing.T) {
	api := httpapi.New(time.UTC)
	Register(api, NewService(nil, time.Now))
	body := call(t, api, http.MethodPut, "/entries", `{"date":"2026-09-07","entries":[{"type":"correction","duration":"1h"},{"type":"correction","duration":"2h"}]}`, http.StatusBadRequest)
	if !strings.Contains(body, "Only one correction entry is allowed per day") {
		t.Fatalf("unexpected error %s", body)
	}
}
