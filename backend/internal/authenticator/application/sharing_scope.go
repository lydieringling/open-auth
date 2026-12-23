package application

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/memberactivity"
	"open-auth/internal/authenticator/memberfeed"
	"open-auth/internal/authenticator/operation"
)

const (
	maxExactOrganizations = 256
	maxOrganizationRoots  = 64
)

type SharingOrganization struct {
	ID     uuid.UUID `json:"id"`
	Parent uuid.UUID `json:"parent_id"`
	Name   string    `json:"name"`
	Kind   string    `json:"kind"`
	State  string    `json:"state"`
}

type SharingTree struct {
	Nodes     []SharingOrganization `json:"nodes"`
	Directory []uuid.UUID           `json:"directory_roots"`
	Revision  string                `json:"revision"`
}

// ReadSharingTree loads one base for personnel or membership history. System
// registration managers may also request all bases for the directory mirror.
func ReadSharingTree(ctx context.Context, tx *sql.Tx, base, registration uuid.UUID) (SharingTree, error) {
	t := SharingTree{Nodes: []SharingOrganization{}, Directory: []uuid.UUID{}}
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE tree(id) AS (
 SELECT id FROM organization WHERE (? OR id=?) AND kind='base' AND state='active'
 UNION ALL SELECT o.id FROM organization o JOIN tree t ON o.parent_id=t.id WHERE o.state<>'draft')
 SELECT o.id,o.parent_id,o.name,o.kind,o.state FROM tree t JOIN organization o USING(id) ORDER BY o.id`, base == uuid.Nil, base[:])
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var n SharingOrganization
		if err = rows.Scan(&n.ID, &n.Parent, &n.Name, &n.Kind, &n.State); err != nil {
			return t, err
		}
		t.Nodes = append(t.Nodes, n)
	}
	if err = rows.Err(); err != nil {
		return t, err
	}
	rows.Close()
	if len(t.Nodes) == 0 {
		return t, authenticator.ErrForbidden
	}
	if registration != uuid.Nil {
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(d.root_ids,JSON_ARRAY()) FROM app_registration r
 LEFT JOIN app_directory d ON d.registration_id=r.id WHERE r.id=? AND (? OR r.base_id=?) AND r.state<>'closed'`, registration[:], base == uuid.Nil, base[:]).Scan(&raw)
		if err == sql.ErrNoRows {
			return t, authenticator.ErrMissing
		}
		if err != nil {
			return t, err
		}
		if err = json.Unmarshal(raw, &t.Directory); err != nil {
			return t, err
		}
	}
	t.Revision = memberfeed.Hash([]any{t.Nodes, t.Directory})
	return t, nil
}

type SharingCoverage struct {
	Current []uuid.UUID `json:"current"`
	History []uuid.UUID `json:"history"`
	Version string      `json:"scope_version"`
}

func (t SharingTree) coverage(p memberfeed.Policy, personnel bool) (SharingCoverage, error) {
	nodes := make(map[uuid.UUID]SharingOrganization, len(t.Nodes))
	for _, node := range t.Nodes {
		nodes[node.ID] = node
	}
	match := func(id uuid.UUID, roots []uuid.UUID) bool {
		for id != uuid.Nil {
			if slices.Contains(roots, id) {
				return true
			}
			id = nodes[id].Parent
		}
		return false
	}
	for _, ids := range [][]uuid.UUID{p.Orgs, p.History, p.OrgRoots, p.HistoryRoots} {
		for _, id := range ids {
			if _, ok := nodes[id]; !ok {
				return SharingCoverage{}, authenticator.ErrForbidden
			}
		}
	}
	out := SharingCoverage{Current: []uuid.UUID{}, History: []uuid.UUID{}}
	reviewed := make(map[uuid.UUID]SharingOrganization)
	for _, node := range t.Nodes {
		current := slices.Contains(p.Orgs, node.ID) || match(node.ID, p.OrgRoots)
		history := slices.Contains(p.History, node.ID) || match(node.ID, p.HistoryRoots)
		if !current && !history {
			continue
		}
		// Include names and paths in the reviewed snapshot, even when a directory
		// root currently excludes the selected organization.
		for id := node.ID; id != uuid.Nil; id = nodes[id].Parent {
			reviewed[id] = nodes[id]
		}
		if personnel && !match(node.ID, t.Directory) {
			continue
		}
		if current && node.State == "active" {
			out.Current = append(out.Current, node.ID)
		}
		if history {
			out.History = append(out.History, node.ID)
		}
	}
	out.Version = memberfeed.Hash([]any{reviewedByID(t.Nodes, reviewed), t.Directory, out.Current, out.History})
	return out, nil
}

func reviewedByID(nodes []SharingOrganization, reviewed map[uuid.UUID]SharingOrganization) []SharingOrganization {
	out := make([]SharingOrganization, 0, len(reviewed))
	for _, node := range nodes {
		if _, ok := reviewed[node.ID]; ok {
			out = append(out, node)
		}
	}
	return out
}

func sharingPolicyHash(p memberfeed.Policy) string {
	sortIDs := func(ids []uuid.UUID) []uuid.UUID {
		ordered := slices.Clone(ids)
		slices.SortFunc(ordered, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
		return ordered
	}
	p.Orgs, p.History = sortIDs(p.Orgs), sortIDs(p.History)
	p.OrgRoots, p.HistoryRoots = sortIDs(p.OrgRoots), sortIDs(p.HistoryRoots)
	p.Read, p.Subscribe = slices.Sorted(slices.Values(p.Read)), slices.Sorted(slices.Values(p.Subscribe))
	return memberfeed.Hash(p)
}

func (t SharingTree) rulesNarrowed(p, old memberfeed.Policy) bool {
	parents := make(map[uuid.UUID]uuid.UUID, len(t.Nodes))
	for _, node := range t.Nodes {
		parents[node.ID] = node.Parent
	}
	within := func(exact, roots, previousExact, previousRoots []uuid.UUID) bool {
		covered := func(id uuid.UUID) bool {
			for ; id != uuid.Nil; id = parents[id] {
				if slices.Contains(previousRoots, id) {
					return true
				}
			}
			return false
		}
		return !slices.ContainsFunc(exact, func(id uuid.UUID) bool { return !slices.Contains(previousExact, id) && !covered(id) }) &&
			!slices.ContainsFunc(roots, func(id uuid.UUID) bool { return !covered(id) })
	}
	return within(p.Orgs, p.OrgRoots, old.Orgs, old.OrgRoots) &&
		within(p.History, p.HistoryRoots, old.History, old.HistoryRoots)
}

func (t SharingTree) compactRoots(p *memberfeed.Policy) {
	if len(p.OrgRoots) < 2 && len(p.HistoryRoots) < 2 {
		return
	}
	parents := make(map[uuid.UUID]uuid.UUID, len(t.Nodes))
	for _, node := range t.Nodes {
		parents[node.ID] = node.Parent
	}
	compact := func(roots []uuid.UUID) []uuid.UUID {
		return slices.DeleteFunc(slices.Clone(roots), func(id uuid.UUID) bool {
			for parent := parents[id]; parent != uuid.Nil; parent = parents[parent] {
				if slices.Contains(roots, parent) {
					return true
				}
			}
			return false
		})
	}
	p.OrgRoots, p.HistoryRoots = compact(p.OrgRoots), compact(p.HistoryRoots)
}

// OrganizationScopeChanged runs with the base's registration locks after the
// organization write. Each affected stream loses its old authorization and epoch
// in the same commit. Expired personnel grants retire without receiving a new version.
func OrganizationScopeChanged(ctx context.Context, tx *sql.Tx, log memberactivity.Log, org uuid.UUID, archived bool) error {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE path(id,parent_id) AS (
 SELECT id,parent_id FROM organization WHERE id=?
 UNION ALL SELECT o.id,o.parent_id FROM path p JOIN organization o ON p.parent_id=o.id)
 SELECT id FROM path`, org[:])
	if err != nil {
		return err
	}
	var ancestors []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ancestors = append(ancestors, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT p.registration_id,p.stream,p.policy,p.authorization,COALESCE(d.root_ids,JSON_ARRAY())
 FROM stream_policy p JOIN app_registration r ON r.id=p.registration_id
 LEFT JOIN app_directory d ON d.registration_id=r.id
 WHERE r.base_id=? AND r.state<>'closed' AND p.stream IN ('personnel','membership_history')
 ORDER BY p.registration_id,p.stream`, log.Org[:])
	if err != nil {
		return err
	}
	type scopeChange struct {
		registration, authorization uuid.UUID
		stream                      string
		current, history            string
		policy                      memberfeed.Policy
	}
	var changes []scopeChange
	for rows.Next() {
		var change scopeChange
		var raw, roots []byte
		if err = rows.Scan(&change.registration, &change.stream, &raw, &change.authorization, &roots); err != nil {
			rows.Close()
			return err
		}
		var directory []uuid.UUID
		if err = json.Unmarshal(raw, &change.policy); err == nil {
			err = json.Unmarshal(roots, &directory)
		}
		if err != nil {
			rows.Close()
			return err
		}
		inBranch := func(roots []uuid.UUID) bool {
			return slices.ContainsFunc(ancestors, func(id uuid.UUID) bool { return slices.Contains(roots, id) })
		}
		if change.stream == memberfeed.HRStream && !inBranch(directory) {
			continue
		}
		if inBranch(change.policy.OrgRoots) || archived && slices.Contains(change.policy.Orgs, org) {
			change.current = "added"
			if archived {
				change.current = "removed"
			}
		}
		if inBranch(change.policy.HistoryRoots) {
			change.history = "added"
			if archived {
				change.history = "retained_archived"
			}
		}
		if change.current != "" || change.history != "" {
			changes = append(changes, change)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, change := range changes {
		if expires := change.policy.Expires; change.stream == memberfeed.HRStream && expires != nil && !time.Now().Before(*expires) {
			if err = expireSharing(ctx, tx, change.registration, log.Org, change.authorization, change.policy); err != nil {
				return err
			}
			continue
		}
		auth := uuid.New()
		if _, err = tx.ExecContext(ctx, `UPDATE stream_policy SET authorization=? WHERE registration_id=? AND stream=?`,
			auth[:], change.registration[:], change.stream); err != nil {
			return err
		}
		if err = memberfeed.Reset(ctx, tx, change.registration, change.stream, uuid.Nil, 0); err != nil {
			return err
		}
		if err = operation.AuditDetails(ctx, tx, log.Actor, log.Org, uuid.Nil, change.registration, log.Operation, "personnel_sharing_scope",
			map[string]any{"stream": change.stream, "organization_id": org, "current": change.current, "history": change.history,
				"previous_authorization_version": change.authorization, "authorization_version": auth}); err != nil {
			return err
		}
		if err = NotifyPersonnelSharing(ctx, tx, log, change.registration, auth, "scope_changed"); err != nil {
			return err
		}
	}
	return nil
}
