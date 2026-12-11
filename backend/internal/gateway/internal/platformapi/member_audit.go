package platformapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/engine"
	"open-auth/internal/gateway/internal/httpx"
)

func (g routes) registerMemberAudit(register registerRoute) {
	const path = api + "/profile/audit"
	register("GET "+path, g.authenticated(false, true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		if !httpx.ValidForm(q, "category", "from", "to", "cursor", "limit") {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		f := platform.MemberAuditFilter{Category: q.Get("category"), Cursor: q.Get("cursor")}
		var err error
		if q.Has("from") {
			f.From, err = time.Parse(time.RFC3339, q.Get("from"))
		}
		if err == nil && q.Has("to") {
			f.To, err = time.Parse(time.RFC3339, q.Get("to"))
		}
		if err == nil && q.Has("limit") {
			f.Limit, err = strconv.Atoi(q.Get("limit"))
		}
		if err != nil {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := g.platform.MemberAuditPage(r.Context(), a, f)
		reply(w, out, err, http.StatusOK)
	}))
	register("GET "+path+"/{id}", g.authenticated(false, true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil || id == uuid.Nil || r.URL.RawQuery != "" {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		out, err := g.platform.MemberAudit(r.Context(), a, id)
		reply(w, out, err, http.StatusOK)
	}))
}
