package platformapi

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"

	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/platform"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/engine"
	"open-auth/internal/gateway/internal/httpx"
)

const sharingBodyLimit = 40960

func (g routes) registerPersonnel(register registerRoute) {
	p := g.platform
	const root = "POST " + api + "/personnel/"
	register("GET "+api+"/personnel/workspace", g.protected(false, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		respond(w, p.PersonnelWorkspace, r.Context(), a)
	}))
	register(root+"grants", writePlatform(g, p.ChangeHRGrant))
	register(root+"sharing-draft", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in platform.HRSharingDraft
		if !httpx.ReadJSONLimit(w, r, &in, sharingBodyLimit) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		v, e := p.PrepareHRSharing(r.Context(), a, in)
		reply(w, v, e, 200)
	}))
	register(root+"confirm", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in platform.ConfirmHR
		if !httpx.ReadJSONLimit(w, r, &in, sharingBodyLimit) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		result, e := p.ConfirmHR(r.Context(), a, r.Header.Get("Idempotency-Key"), in)
		reply(w, result, e, 200)
	}))
	register(root+"submit", writePlatform(g, p.SubmitHR))
	register(root+"decide", writePlatform(g, p.DecideHR))
	register(root+"files/remove", writePlatform(g, p.RemoveHRFile))
	register(root+"preview", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in platform.Proposal
		if !httpx.ReadJSON(w, r, &in) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		v, e := p.PreviewHR(r.Context(), a, in)
		if errors.Is(e, authenticator.ErrConflict) && len(v.Warnings) > 0 {
			httpx.AuditCode(w, "CONFLICT")
			httpx.JSON(w, http.StatusConflict, map[string]any{
				"error":      map[string]any{"code": "CONFLICT", "message": http.StatusText(http.StatusConflict), "retryable": false},
				"request_id": w.Header().Get("X-Request-ID"), "warnings": v.Warnings,
			})
			return
		}
		reply(w, v, e, 200)
	}))
	register(root+"query", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in platform.HRQuery
		if !httpx.ReadJSON(w, r, &in) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		v, e := p.QueryHR(r.Context(), a, in)
		reply(w, v, e, 200)
	}))
	uploads := make(chan struct{}, 4)
	register(root+"files/upload", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		select {
		case uploads <- struct{}{}:
			defer func() { <-uploads }()
		default:
			httpx.BusinessError(w, engine.ErrRateLimit)
			return
		}
		var in platform.FileInput
		meta, e := base64.RawURLEncoding.DecodeString(r.Header.Get("X-File-Metadata"))
		if e != nil || len(meta) > 4096 || json.Unmarshal(meta, &in, json.RejectUnknownMembers(true)) != nil {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, platform.MaxFile))
		if e != nil {
			httpx.Error(w, 413, "FILE_TOO_LARGE")
			return
		}
		v, e := p.UploadHR(r.Context(), a, r.Header.Get("Idempotency-Key"), in, b)
		reply(w, v, e, 200)
	}))
	register(root+"files/download", g.protected(true, func(w http.ResponseWriter, r *http.Request, a session.Actor) {
		var in platform.HRQuery
		if !httpx.ReadJSON(w, r, &in) {
			httpx.BusinessError(w, engine.ErrInput)
			return
		}
		f, b, e := p.DownloadHR(r.Context(), a, in)
		if e != nil {
			httpx.BusinessError(w, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", f.Media)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Write(b)
	}))
}
