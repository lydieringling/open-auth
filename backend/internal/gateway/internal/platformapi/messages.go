package platformapi

import (
	"net/http"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/engine"
	"open-auth/internal/gateway/internal/httpx"
)

func (g routes) registerMessages(register registerRoute) {
	g.messageRoutes(register, api+"/management/messages", false)
	g.messageRoutes(register, api+"/profile/messages", true)
}

func (g routes) messageRoutes(register registerRoute, path string, self bool) {
	p := g.platform
	register("GET "+path, g.authenticated(false, self, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		q := r.URL.Query()
		unread := q.Get("unread")
		kind := q.Get("kind")
		if !httpx.ValidForm(q, "cursor", "unread", "kind") || (unread != "" && unread != "true") || (kind == "" && q.Has("kind")) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		page, err := p.Messages(r.Context(), a, q.Get("cursor"), unread == "true", kind)
		reply(w, page, err, http.StatusOK)
	}))
	register("GET "+path+"/unread", g.authenticated(false, self, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		out, err := p.UnreadMessages(r.Context(), a)
		reply(w, map[string]uint64{"unread": out}, err, http.StatusOK)
	}))
	for _, markRead := range []bool{false, true} {
		pattern := "GET " + path + "/{id}"
		if markRead {
			pattern = "POST " + path + "/{id}/read"
		}
		register(pattern, g.authenticated(markRead, self, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
			id, err := uuid.Parse(r.PathValue("id"))
			if err != nil || id == uuid.Nil || (markRead && !httpx.ReadJSON(w, r, &struct{}{})) {
				httpx.BusinessError(w, engine.ErrInput)
				return
			}
			out, err := p.Message(r.Context(), a, id, markRead)
			reply(w, out, err, http.StatusOK)
		}))
	}
}
