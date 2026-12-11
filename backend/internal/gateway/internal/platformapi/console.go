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

func (g routes) registerConsoleQueries(register registerRoute) {
	p := g.platform
	register("GET "+api+"/management/summary", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		org, err := httpx.QueryID(r, "acting_org_id")
		if err != nil || !httpx.ValidForm(q, "scope", "acting_org_id") ||
			(q.Has("acting_org_id") && (org == uuid.Nil || q.Get("scope") != "organization")) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.Summary(r.Context(), a, q.Get("scope"), org)
		reply(w, out, err, http.StatusOK)
	}))
	register("GET "+api+"/management/system-organizations/children", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		parent, err := httpx.QueryID(r, "parent_id")
		archived := q.Get("include_archived")
		if err != nil || !httpx.ValidForm(q, "parent_id", "cursor", "include_archived") || (archived != "" && archived != "true") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		page, err := p.SystemDirectory(r.Context(), a, parent, q.Get("cursor"), false, platform.DirectoryFilter{IncludeArchived: archived == "true"})
		reply(w, page, err, http.StatusOK)
	}))
	register("GET "+api+"/management/system-organizations/search", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		if !httpx.ValidForm(q, "q", "kind", "state", "cursor") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		page, err := p.SystemDirectory(r.Context(), a, uuid.Nil, q.Get("cursor"), true,
			platform.DirectoryFilter{Search: q.Get("q"), Kind: q.Get("kind"), State: q.Get("state")})
		reply(w, page, err, http.StatusOK)
	}))
	register("GET "+api+"/management/system-organizations/{id}/path", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.SystemDirectoryPath(r.Context(), a, id)
		reply(w, out, err, http.StatusOK)
	}))
	register("GET "+api+"/management/requests/page", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		if q.Get("view") == "personal" {
			if !httpx.ValidForm(q, "view", "state", "cursor") {
				httpx.BusinessError(w, engine.ErrInput)
				return
			}
			page, err := p.RequestPage(r.Context(), a, uuid.Nil, q.Get("cursor"), platform.RequestFilter{Personal: true, State: q.Get("state")})
			reply(w, page, err, http.StatusOK)
			return
		}
		org, err := httpx.QueryID(r, "acting_org_id")
		actionable := q.Get("actionable")
		if err != nil || !httpx.ValidForm(q, "acting_org_id", "cursor", "kind", "state", "actionable", "q", "side", "from", "to") ||
			(actionable != "" && actionable != "true") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		filter := platform.RequestFilter{
			Kind: q.Get("kind"), State: q.Get("state"), Actionable: actionable == "true", Search: q.Get("q"), Side: q.Get("side"),
		}
		for name, field := range map[string]*time.Time{"from": &filter.From, "to": &filter.To} {
			if raw := q.Get(name); raw != "" {
				*field, err = time.Parse(time.RFC3339Nano, raw)
				if err != nil || field.UTC().Year() < 1000 || field.UTC().Year() > 9999 {
					httpx.BusinessError(w, engine.ErrInput)
					return
				}
			}
		}
		page, err := p.RequestPage(r.Context(), a, org, q.Get("cursor"), filter)
		reply(w, page, err, http.StatusOK)
	}))
	register("GET "+api+"/management/accounts/activations", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		org, err := httpx.QueryID(r, "acting_org_id")
		if err != nil || !httpx.ValidForm(q, "acting_org_id", "cursor", "state") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.PendingActivations(r.Context(), a, org, q.Get("cursor"), q.Get("state"))
		reply(w, out, err, http.StatusOK)
	}))
	register("GET "+api+"/management/registrations/page", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		base, err := httpx.QueryID(r, "base_id")
		if err != nil || !httpx.ValidForm(q, "base_id", "cursor", "state") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := p.RegistrationPage(r.Context(), a, base, q.Get("cursor"), q.Get("state"))
		reply(w, out, err, http.StatusOK)
	}))
}
