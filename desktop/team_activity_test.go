package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/teamroster"
)

func TestTeamActivityKeepsOutstandingExchangesAndRecentHistory(t *testing.T) {
	input := []teamroster.Exchange{
		{ID: "waiting", ReplyTo: teamroster.ReplyToSender, State: teamroster.ExchangeReplied, Digest: "private-digest"},
		{ID: "queued", State: teamroster.ExchangeQueued, RequestID: "private-request"},
	}
	for i := range 60 {
		input = append(input, teamroster.Exchange{ID: fmt.Sprint(i), At: time.Unix(int64(i), 0), State: teamroster.ExchangeReplied, ReplyTo: teamroster.ReplyToUser})
	}
	rows := teamExchangeViews(input)
	if len(rows) != 52 || rows[0].ID != "59" || rows[49].ID != "10" || rows[50].ID != "waiting" || rows[51].ID != "queued" {
		t.Fatal("lost open requests or wrong history bounds")
	}
	encoded, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(encoded), "private-") {
		t.Fatal("request identity or digest leaked")
	}
}

func TestTeamActivityShowsAuthoritativeRound(t *testing.T) {
	_, roster, group := teamOrganizationFixture(t)
	first, second := roster.Agents[0].ID, roster.Agents[1].ID
	state := teamroster.RoundState{Round: 1, Speaking: &teamroster.Speaking{Slot: teamroster.Slot{Member: first, Cause: teamroster.CauseUser}, Key: "test"},
		Queue: []teamroster.Slot{{Member: second, Cause: teamroster.CauseMention}}, Working: []string{second}}
	store := desktopTeamStore()
	if err := store.SaveRound(t.Context(), group, state); err != nil {
		t.Fatal(err)
	}
	got, err := teamGroupStatus(store, group)
	if err != nil || got.Speaking != first || !slices.Equal(got.Queued, []string{second}) || !slices.Equal(got.Working, state.Working) || len(got.Parked) != 0 {
		t.Fatalf("invalid running state: %+v %v", got, err)
	}
	state.Speaking = nil
	state.Working = nil
	state.Parked, state.Queue = state.Queue, nil
	if err := store.SaveRound(t.Context(), group, state); err != nil {
		t.Fatal(err)
	}
	got, err = teamGroupStatus(store, group)
	if err != nil || got.Speaking != "" || len(got.Queued) != 0 || len(got.Working) != 0 || !slices.Equal(got.Parked, []string{second}) {
		t.Fatalf("invalid parked state: %+v %v", got, err)
	}
}

func TestTeamScheduleRejectsElapsedOnceWhenEnabled(t *testing.T) {
	a, roster, _ := teamOrganizationFixture(t)
	book, err := a.GetTeamSchedules()
	if err != nil {
		t.Fatal(err)
	}
	request := SaveTeamScheduleRequest{RequestID: "expired-once", ExpectedRosterRevision: roster.Revision, ExpectedRevision: book.Revision, Schedule: teamroster.Schedule{
		Name: "Check", Agent: roster.Agents[0].ID, Prompt: "Check", Timezone: "UTC", Anchor: time.Now().Add(-time.Hour), Repeat: "once", Enabled: true, Days: []int{}}}
	res, err := a.SaveTeamSchedule(request)
	if err != nil || res.Outcome != "rejected" || len(res.View.Schedules) != 0 {
		t.Fatalf("saved an elapsed time: %+v %v", res, err)
	}
	request.Schedule.Enabled = false
	request.RequestID = "inactive-once"
	res, err = a.SaveTeamSchedule(request)
	if err != nil || res.Outcome != "applied" || len(res.View.Schedules) != 1 {
		t.Fatalf("could not save a manual schedule: %+v %v", res, err)
	}
}
