package personnel

import (
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestVerifiedIntervals(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	t1 := Timeline{{ID: first, Kind: "employment", From: "2026-01-01", Until: "2026-06-01"}, {ID: second, Kind: "employment", From: "2026-07-01"}, {ID: uuid.New(), Kind: "staff", Employment: first, Value: "00A", From: "2026-01-01", Until: "2026-06-01"}}
	if e := t1.Check(); e != nil {
		t.Fatal(e)
	}
	old := t1[2]
	newNumber := old
	newNumber.Value = "00a"
	if !old.Collision(newNumber) {
		t.Fatal("missed normalized collision")
	}
	newNumber.From = "2026-06-01"
	newNumber.Until = ""
	if old.Collision(newNumber) {
		t.Fatal("adjacent intervals")
	}
	gap := t1.Project(Day("2026-06-01"), Fields, nil, nil)
	if gap["employment_start"].Value != nil || gap["staff_number"].Value != nil || gap["employment_status"].Value != "separated" {
		t.Fatal(gap)
	}
	now := t1.Project(Day("2026-07-01"), Fields, nil, nil)
	if now["employment_until"].State != "open" || now["employment_start"].Value != "2026-07-01" || now["staff_number"].Value != nil {
		t.Fatal(now)
	}
	c := &Contract{Hire: "2026-07-01", Position: "Inspector", Number: "A-1", Type: "primary", Period: Period{Kind: "indefinite", From: "2026-07-01"}, Trial: Period{Kind: "none"}}
	t1 = append(t1, Fact{ID: uuid.New(), Kind: "contract", Employment: second, From: "2026-07-01", Contract: c})
	if e := t1.Check(); e != nil {
		t.Fatal(e)
	}
	if t1.Project(Day("2026-07-01"), Fields, nil, nil)["probation_period"].State != "none" {
		t.Fatal("explicit no trial lost")
	}
	c.Trial = Period{Kind: "fixed", From: "2026-06-30", Until: "2026-07-02"}
	if t1.Check() == nil {
		t.Fatal("trial started before contract")
	}
	if !Day("2026-07-01").Equal(time.Date(2026, 6, 30, 16, 0, 0, 0, time.UTC)) {
		t.Fatal("calendar")
	}
}

func TestRenewalAndEarlyTermination(t *testing.T) {
	stage, first := uuid.New(), uuid.New()
	timeline := Timeline{
		{ID: stage, Kind: "employment", From: "2025-12-15"},
		{ID: first, Kind: "contract", Employment: stage, From: "2026-01-01", Until: "2026-02-01", Contract: &Contract{
			Hire: "2026-01-01", Position: "Original", Number: "A", Type: "primary",
			Period: Period{"fixed", "2026-01-01", "2027-01-01"}, Trial: Period{"fixed", "2026-01-01", "2026-04-01"},
		}},
		{ID: uuid.New(), Kind: "contract", Employment: stage, From: "2026-02-01", Contract: &Contract{
			Hire: "2025-12-15", Position: "Updated", Number: "B", Type: "primary", Previous: first,
			Period: Period{Kind: "indefinite", From: "2026-02-01"}, Trial: Period{Kind: "none"},
		}},
	}
	if err := timeline.Check(); err != nil {
		t.Fatal(err)
	}
	before := timeline.Project(Day("2026-01-31"), Fields, nil, nil)
	period := before["contract_period"].Value.(map[string]any)
	if period["until"] != "2027-01-01" || period["effective_until"] != "2026-02-01" || before["probation_period"].Value.(Period).Until != "2026-02-01" {
		t.Fatal(before)
	}
	after := timeline.Project(Day("2026-02-01"), Fields, nil, nil)
	if after["probation_period"].State != "none" || after["employment_start"].Value != "2025-12-15" || timeline[1].Contract.Hire != "2026-01-01" || timeline[1].Contract.Position != "Original" {
		t.Fatal(after)
	}
	timeline[1].Until = "2026-02-02"
	if timeline.Check() == nil {
		t.Fatal("overlapping renewal accepted")
	}
}

func TestVerifiedNoPosition(t *testing.T) {
	stage, org, first, second := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	facts := Timeline{
		{ID: stage, Kind: "employment", From: "2026-01-01"},
		{ID: uuid.New(), Kind: "position", Employment: stage, From: "2026-06-03T00:00:00Z", Membership: first, Org: org, PositionNone: true},
		{ID: uuid.New(), Kind: "position", Employment: stage, From: "2026-06-03T00:00:00Z", Membership: second, Org: org,
			Position: uuid.New(), Dictionary: 1, Value: "Inspector", Code: "QC"},
	}
	if err := facts.Check(); err != nil {
		t.Fatal(err)
	}
	at := Day("2026-06-04")
	scopes := []struct {
		relation uuid.UUID
		state    string
	}{{uuid.New(), "unknown"}, {first, "none"}, {second, "verified"}}
	for _, scope := range scopes {
		field := facts.Project(at, []string{"position"}, []uuid.UUID{scope.relation}, nil)["position"]
		if field.State != scope.state || (scope.state != "verified" && field.Value != nil) {
			t.Fatalf("wanted %s, got %+v", scope.state, field)
		}
	}
	mixed := facts.Project(at, []string{"position"}, []uuid.UUID{first, second}, nil)["position"]
	positions, ok := mixed.Value.([]Assignment)
	if mixed.State != "verified" || !ok || len(positions) != 2 || positions[0].State != "none" || positions[1].Code != "QC" {
		t.Fatal(mixed)
	}
	facts[1].Position = uuid.New()
	if facts.Check() == nil {
		t.Fatal("a verified absence cannot carry a position")
	}
}
