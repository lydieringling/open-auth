export const EMPTY_ID = '00000000-0000-0000-0000-000000000000';

export interface Relation { id: string; organization_id: string; name: string; ancestor_path: string; kind?: string }
export interface Person { id: string; display_name: string; login_name: string; state: string; frozen: boolean; version: string }
export interface Me extends Person {
  email: string; phone: string; system_admin: boolean; base_id: string; navigation_scope: string;
  login_alias: string; kind: AccountKind; time_zone: string;
  duties: Relation[]; memberships: Relation[];
  session_expires_at?: string; session_authenticated_at?: string;
}
export interface Organization { id: string; parent_id: string; name: string; kind: string; state: string; version: string }
export interface OrganizationDetail extends Organization {
  path: Organization[]; in_custody: boolean; roster_open: boolean;
  bootstrap?: { id: string; state: string; candidate_accepted_at?: string };
}
export interface DirectoryNode extends Organization { has_children: boolean; roster_open: boolean }
export interface OrganizationCandidate { id: string; name: string; ancestor_path: string; ambiguous: boolean }
export interface CursorPage<T> { data: T[]; next_cursor?: string }
export type DirectoryPage = CursorPage<DirectoryNode>;
export interface DutySummary { id: string; display_name: string; avatar_thumbnail?: string }
export type AccountKind = 'standard' | 'cross_base';
export interface Member extends Person {
  avatar_thumbnail?: string;
  membership_id: string; kind?: AccountKind; login_alias?: string; phone?: string; email?: string;
  in_roster: boolean; position_name?: string;
  hire_date: string | null; hire_date_exempt: boolean;
}
export interface MemberDetail extends Member { base_id: string; can_manage: boolean; activation_channel?: 'email' | 'in_person' }
export interface PendingActivation extends Person {
  avatar_thumbnail?: string;
  kind: AccountKind; activation_state: string; channel?: string;
  mail_state?: 'pending' | 'sent' | 'cancelled' | 'failed'; action_expires_at?: string;
}
export interface RosterMember { id: string; display_name: string; avatar_thumbnail?: string; email: string; state: string }
export interface RosterPage { data: RosterMember[]; next_cursor?: string }
export interface PositionEntry { id: string; code: string; name: string; enabled: boolean; version: string }
export interface PositionCatalog { entries: PositionEntry[]; can_edit: boolean }
export interface MembershipRevision {
  version: string; valid_from: string; valid_until?: string; recorded_at: string;
  actor_id?: string; operation_id?: string; source: 'baseline' | 'account' | 'administrative' | 'approval' | 'correction' | 'backfill'; reason: string;
}
export interface PositionHistory {
  id: string; position_id: string; code: string; name: string; assigned_name: string; enabled: boolean; version: string;
  valid_from: string; valid_until?: string; recorded_at: string; actor_id: string; reason: string; end_reason?: string;
}
export interface RosterRelationship {
  id: string; organization_id: string; organization: string; current: boolean; position_version: string;
  revisions: MembershipRevision[]; positions: PositionHistory[];
}
export interface Approval {
  avatar_thumbnail?: string;
  id: string; kind: string; state: string; organization: string; applicant: string; reason: string;
  version: string; side: string; step_org_id: string; can_accept: boolean; can_withdraw: boolean;
  can_decide: boolean; decision?: string; candidate_accepted_at?: string;
  steps?: { side: string; organization: string; decision?: string; decided_at?: string }[];
  created_at?: string; expires_at?: string; updated_at?: string; decided_at?: string;
  is_applicant?: boolean; applicant_login_name?: string;
  steps_scope?: 'request' | 'workspace';
  pending_sides?: string[];
  impact?: {
    old_organization?: string; old_membership_id?: string; duty_id?: string;
    retained_memberships?: { id: string; organization: string }[];
    retained_duties?: { id: string; organization: string }[];
    retained_truncated?: boolean; bootstrap_membership?: boolean;
  };
}
export type SessionPolicy = 'managed' | 'autonomous';
export const autonomousCredentialMaxTtl = 2592000;

export interface Application {
  id: string; base_id: string; name: string; app_key: string; state: string; client_id: string; audience: string;
  base_name: string;
  version: string; has_logo: boolean; branding_version: string; redirect_uri?: string; ttl_seconds?: number;
  launch_uri?: string;
  session_policy: SessionPolicy;
  member_sharing?: {
    profile_events: boolean; history_events: boolean; history_org_ids: string[];
    history_from?: string; history_until?: string;
  };
  sync_display_name: boolean; sync_avatar?: boolean; sync_time_zone: boolean; sync_employee_number?: boolean; credential_version: string; oidc_secret_version: string;
}
export interface Source {
  id: string; upstream_id: string; registration_id: string; organization: string; organization_id: string;
  kind: string; active: boolean; can_revoke: boolean; active_descendants?: number;
}
export interface PersonalApplication {
  id: string; name: string; state: string; available: boolean; base_member: boolean; base_duty: boolean;
  base_id: string; base_name: string;
  quick_login: boolean; entry_url?: string;
  session_policy: SessionPolicy;
  unavailable_reason?: string; has_logo?: boolean; branding_version?: string;
  sources: { id: string; kind: string; organization: string }[];
}
export interface Result {
  id: string; state: string; version?: string; operation_id?: string; secret_unavailable?: boolean; login_name?: string;
  action_code?: string; client_secret?: string; application_credential?: string;
  delivery?: {
    committed_events: number; materialized_events: number; delivered_events: number; acked_events: number;
    reconciled_events: number; unconfirmed_closed_events: number;
    mail?: { id: string; state: string; attempts: number; last_error_code?: string }[];
    pending_event_tasks?: string[];
  };
}

export interface Profile { employee_number?: string | null; previous_login_at?: string | null; display_name: string; phone: string | null; has_avatar: boolean; version: string; time_zone: string; hire_date: string | null }
export interface Delivery {
  state: string; credential_expires_at?: string; close_at?: string; stream_epoch: string;
  session_policy: SessionPolicy;
  committed_seq: string; materialized_seq: string; delivered_seq: string; acked_seq: string;
  event_acked_seq: string; reconciled_seq: string;
  needs_reconcile: boolean; oldest_pending_at?: string; unconfirmed_closure: boolean;
  instances: { instance_name: string; last_heartbeat: string; credential_version: string; connected: boolean }[];
}
export const mappingModes = ['complete', 'partial'] as const;
export type MappingMode = typeof mappingModes[number];
export interface ApplicationDirectoryPolicy {
  mapping_mode: MappingMode | 'legacy'; permission: 'none' | 'mirror' | 'lookup'; local_accounts: 'disabled' | 'maintenance' | 'unmapped' | 'all';
  scope_version: string; epoch: string; ready: boolean; root_ids: string[]; include_duties: boolean;
  include_positions: boolean; include_hire_date: boolean; mapping_ready: boolean;
  snapshot_watermark?: string; source_ack: string; source_pending: string; acked_seq: string; delivered_seq: string;
  lag_seconds: number; last_ack_at?: string;
}
export interface AuditEntry {
  field?: string;
  id: string; occurred_at: string; actor_id?: string; subject_id?: string; scope_org_id?: string;
  registration_id?: string; action: string; outcome: 'success' | 'denied' | 'error'; result_code: string;
  operation_id?: string; request_id?: string;
}

export function scoped(resource: string, organization: string, extra?: Record<string, string>) {
  const query = new URLSearchParams({ acting_org_id: organization, ...extra });
  return '/management/' + resource + '?' + query;
}
