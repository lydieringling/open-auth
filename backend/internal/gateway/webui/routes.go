package webui

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

type pageRoute struct {
	pattern string
	query   map[string]string
}

const sideValues = "target|source|superior|system"
const organizationActions = "rename|archive"
const memberActions = "removeMember|assign|status|renameAccount|activate|reset|change|hireDate"

var auditQuery = map[string]string{"operation": "id", "task": "id", "tab": "personal", "record": "id"}
var approvalQuery = map[string]string{"kind": "register|join|transfer|assign_child|leave|resign|bootstrap", "state": "actionable|all|pending|approved|rejected|withdrawn|expired|invalid"}
var activationQuery = map[string]string{"state": "all|needs_action|mail_pending|awaiting_recipient"}
var personnelRoleQuery = map[string]string{"role": "id", "version": "version"}

// Keep the page entry and the post-login destinations on the same route table.
// Public pages and credential actions do not need a post-login destination.
var consolePages = []pageRoute{
	{"/account", map[string]string{"view": "profile|security|personnel", "section": "messages|audit", "message": "id", "record": "id", "unread": "true"}},
	{"/account/audit", map[string]string{"record": "id"}},
	{"/account/requests", map[string]string{"action": "create"}},
	{"/account/requests/{requestId}", map[string]string{"decision": "accept|withdraw"}},
	{"/account/messages", map[string]string{"kind": "approval|invitation|result|member_change|personnel", "unread": "true"}},
	{"/account/messages/{messageId}", nil},
	{"/account/organizations", nil},
	{"/account/organizations/{orgId}", nil},
	{"/account/organizations/{orgId}/members", nil},
	{"/account/applications", map[string]string{"notice": "restricted"}},
	{"/orgs", nil},
	{"/orgs/personnel", map[string]string{"role": "id", "version": "version", "tab": "people|requests|tasks|grants|confirmation|audit"}},
	{"/orgs/personnel/people/{personId}", map[string]string{"role": "id", "version": "version", "as_of": "utc_instant"}},
	{"/orgs/personnel/people/{personId}/history", map[string]string{"role": "id", "version": "version", "as_of": "utc_instant", "revision": "version"}},
	{"/orgs/personnel/people/{personId}/change", personnelRoleQuery},
	{"/orgs/personnel/people/{personId}/position", personnelRoleQuery},
	{"/orgs/personnel/requests/{requestId}", personnelRoleQuery},
	{"/orgs/personnel/requests/{requestId}/withdraw", personnelRoleQuery},
	{"/orgs/personnel/requests/{requestId}/cancel", personnelRoleQuery},
	{"/orgs/personnel/tasks/{requestId}", personnelRoleQuery},
	{"/orgs/personnel/tasks/{requestId}/review", personnelRoleQuery},
	{"/orgs/personnel/grants/issue", personnelRoleQuery},
	{"/orgs/personnel/grants/current", personnelRoleQuery},
	{"/orgs/personnel/grants/{grantId}/revoke", personnelRoleQuery},
	{"/orgs/personnel/grants/{grantId}/pause", personnelRoleQuery},
	{"/orgs/personnel/confirmation", personnelRoleQuery},
	{"/orgs/{actingOrgId}", map[string]string{"action": "rename|create"}},
	{"/orgs/{actingOrgId}/children/{childOrgId}", map[string]string{"action": organizationActions + "|duty"}},
	{"/orgs/{actingOrgId}/members", map[string]string{"action": "create|add"}},
	{"/orgs/{actingOrgId}/members/{accountId}", map[string]string{"action": memberActions}},
	{"/orgs/{actingOrgId}/duties", map[string]string{"action": "change"}},
	{"/orgs/{actingOrgId}/approvals", approvalQuery},
	{"/orgs/{actingOrgId}/approvals/accounts", activationQuery},
	{"/orgs/{actingOrgId}/approvals/{requestId}/{side}", map[string]string{"decision": "approve|reject"}},
	{"/orgs/{actingOrgId}/grants", nil},
	{"/orgs/{actingOrgId}/grants/{registrationId}", map[string]string{"action": "grant"}},
	{"/orgs/{actingOrgId}/grants/{registrationId}/sources/{sourceId}", map[string]string{"action": "revoke"}},
	{"/orgs/{actingOrgId}/audit", auditQuery},
	{"/system", nil},
	{"/system/organizations", map[string]string{"action": "create", "node": "id"}},
	{"/system/organizations/{orgId}", map[string]string{"action": organizationActions + "|create"}},
	{"/system/organizations/{orgId}/members", map[string]string{"action": "create|add"}},
	{"/system/organizations/{orgId}/members/{accountId}", map[string]string{"action": memberActions}},
	{"/system/organizations/{orgId}/duties", map[string]string{"action": "change"}},
	{"/system/approvals", approvalQuery},
	{"/system/approvals/accounts", activationQuery},
	{"/system/approvals/{requestId}/{side}", map[string]string{"decision": "approve|reject"}},
	{"/system/accounts", map[string]string{"action": "create"}},
	{"/system/accounts/{accountId}", map[string]string{"action": memberActions + "|alias"}},
	{"/system/registrations", map[string]string{"action": "create"}},
	{"/system/registrations/{registrationId}", map[string]string{"view": "settings|lifecycle|delivery|directory|sources"}},
	{"/system/registrations/{registrationId}/sources/{sourceId}", map[string]string{"action": "revoke"}},
	{"/system/audit", auditQuery},
	{"/organizations", map[string]string{"org": "id", "account": "id", "scope": "id", "action": organizationActions + "|" + memberActions}},
	{"/applications", map[string]string{"app": "id", "source": "id", "view": "sources|settings", "action": "revoke"}},
	{"/approvals", map[string]string{"request": "id", "side": "|" + sideValues, "decision": "approve|reject|accept|withdraw"}},
	{"/audit", auditQuery},
}

func CrossBaseReturnPath(raw string) bool {
	path, search, _ := strings.Cut(raw, "?")
	query, err := url.ParseQuery(search)
	if err != nil {
		return false
	}
	return path == "/account" && query.Get("view") != "security" && query.Get("view") != "personnel" || path == "/account/applications" || path == "/account/audit"
}

func ValidReturnPath(raw string) bool {
	if len(raw) > 1024 || !strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, "\\#") {
		return false
	}
	target, err := url.ParseRequestURI(raw)
	if err != nil || target.IsAbs() || target.Host != "" || target.RawPath != "" || target.ForceQuery {
		return false
	}
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil {
		return false
	}
	path := strings.Split(target.Path, "/")
	for _, route := range consolePages {
		if !matchPage(route.pattern, path) {
			continue
		}
		for key, values := range query {
			rule := route.query[key]
			if len(values) != 1 || rule == "" || !validPageValue(rule, values[0]) {
				return false
			}
		}
		if target.Path == "/account" && (query.Has("view") && len(query) != 1 ||
			(query.Has("message") || query.Has("unread")) && query.Get("section") != "messages" ||
			query.Has("record") && query.Get("section") != "audit") {
			return false
		}
		if (target.Path == "/orgs/personnel" || strings.HasPrefix(target.Path, "/orgs/personnel/")) &&
			(query.Has("version") && !query.Has("role") || query.Get("role") == uuid.Nil.String()) {
			return false
		}
		return true
	}
	return false
}

func matchPage(pattern string, path []string) bool {
	parts := strings.Split(pattern, "/")
	if len(path) != len(parts) {
		return false
	}
	for i, part := range parts {
		switch {
		case part == "{side}":
			if !validPageValue(sideValues, path[i]) {
				return false
			}
		case strings.HasPrefix(part, "{"):
			if !validPageValue("id", path[i]) || path[i] == uuid.Nil.String() {
				return false
			}
		case part != path[i]:
			return false
		}
	}
	return true
}

func validPageValue(rule, value string) bool {
	switch rule {
	case "id":
		id, err := uuid.Parse(value)
		return err == nil && strings.EqualFold(id.String(), value)
	case "version":
		version, err := strconv.ParseUint(value, 10, 64)
		return err == nil && version > 0 && strconv.FormatUint(version, 10) == value
	case "utc_instant":
		const layout = "2006-01-02T15:04:05.000Z"
		instant, err := time.Parse(layout, value)
		return err == nil && instant.Format(layout) == value
	}
	for option := range strings.SplitSeq(rule, "|") {
		if option == value {
			return true
		}
	}
	return false
}
