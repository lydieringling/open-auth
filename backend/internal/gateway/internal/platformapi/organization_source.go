package platformapi

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/engine"
	"open-auth/internal/gateway/internal/httpx"
)

func (g routes) registerOrganizationSource(register registerRoute) {
	p := g.platform
	register("GET "+api+"/management/directory/{id}/open-members", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		id, err := uuid.Parse(r.PathValue("id"))
		q := r.URL.Query()
		if err != nil || id == uuid.Nil || !httpx.ValidForm(q, "cursor") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.OpenRoster(r.Context(), a, id, q.Get("cursor"))
		reply(w, out, err, http.StatusOK)
	}))
	register("POST "+api+"/management/organizations/{id}/roster-visibility", writePlatformID(g, p.SetRosterVisibility))
	register("POST "+api+"/management/organizations/{id}/roster-check", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in struct {
			Date     string                     `json:"as_of"`
			TimeZone string                     `json:"time_zone"`
			Source   string                     `json:"source"`
			People   []platform.RosterCandidate `json:"people"`
		}
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || !httpx.ReadJSON(w, r, &in) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		at, valid := historyTime("", in.Date, in.TimeZone)
		if !valid || at == nil {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.CheckRoster(r.Context(), a, id, in.Date, in.TimeZone, in.Source, *at, in.People)
		reply(w, out, err, http.StatusOK)
	}))
	register("GET "+api+"/management/organizations/{id}/positions", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil || r.URL.RawQuery != "" {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.Positions(r.Context(), a, id)
		reply(w, out, err, http.StatusOK)
	}))
	register("POST "+api+"/management/organizations/{id}/positions", writePlatformID(g, p.SavePosition))
	register("POST "+api+"/management/memberships/{id}/position", writePlatformID(g, p.SetMemberPosition))
	register("POST "+api+"/management/memberships/history", writePlatform(g, p.CorrectMembership))
	register("GET "+api+"/management/accounts/{id}/membership-history", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		id, idErr := uuid.Parse(r.PathValue("id"))
		org, err := httpx.QueryID(r, "acting_org_id")
		at, valid := historyTime(q.Get("at"), q.Get("on"), q.Get("time_zone"))
		if idErr != nil || id == uuid.Nil || err != nil || !valid || !httpx.ValidForm(q, "acting_org_id", "at", "on", "time_zone") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.MembershipHistory(r.Context(), a, org, id, at)
		reply(w, out, err, http.StatusOK)
	}))
}

func historyTime(instant, date, zone string) (*time.Time, bool) {
	switch {
	case instant != "" && date == "" && zone == "":
		at, err := time.Parse(time.RFC3339Nano, instant)
		at = at.UTC()
		return &at, err == nil && at.Year() >= 1000
	case date != "" && instant == "" && zone != "" && zone != "Local":
		location, err := time.LoadLocation(zone)
		if err != nil {
			return nil, false
		}
		return businessDayStart(date, location)
	default:
		return nil, instant == "" && date == "" && zone == ""
	}
}

func businessDayStart(date string, location *time.Location) (*time.Time, bool) {
	midnight, err := time.Parse(time.DateOnly, date)
	if err != nil || midnight.Year() < 1000 {
		return nil, false
	}
	// Find the first zone interval that overlaps this civil date. IANA offsets
	// are within 24 hours, including on dates with a skipped or repeated midnight.
	const day = 24 * time.Hour
	limit := midnight.Add(2 * day)
	for start := midnight.Add(-day).In(location); start.Before(limit); {
		_, offset := start.Zone()
		_, end := start.ZoneBounds()
		if !end.IsZero() && !end.After(start) {
			// Go can report a leap year's last UTC day as the end of an extrapolated interval.
			end = time.Date(start.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC)
		}
		at := midnight.Add(-time.Duration(offset) * time.Second)
		if at.Before(start) {
			at = start.UTC()
		}
		if (end.IsZero() || at.Before(end)) && at.In(location).Format(time.DateOnly) == date {
			return &at, true
		}
		if end.IsZero() {
			break
		}
		start = end.In(location)
	}
	return nil, false
}
