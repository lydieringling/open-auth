export const messageReadEvent = 'open-auth-message-read';

export const messageEndpoint = (restricted: boolean) => restricted ? '/profile/messages' : '/management/messages';

export function messagePath(restricted: boolean, id?: string) {
  if (restricted) return '/account?section=messages' + (id ? '&message=' + encodeURIComponent(id) : '');
  return '/account/messages' + (id ? '/' + encodeURIComponent(id) : '');
}

export function memberAuditPath(id?: string, listPath = '/account/audit') {
  const params = new URLSearchParams();
  if (listPath !== '/account/audit') params.set('tab', 'personal');
  if (id) params.set('record', id);
  return listPath + (params.size ? '?' + params : '');
}

export interface MemberChange {
  category: string;
  action: string;
  result: string;
  label?: string;
  registration_id?: string;
  before?: string;
  after?: string;
  decision?: string;
  side?: string;
  fields?: string[];
  effective_at?: string;
  applied_at?: string;
}

export interface MemberAuditEntry {
  id: string;
  occurred_at: string;
  actor_id?: string;
  actor_name?: string;
  acting_org_id?: string;
  acting_org_name?: string;
  approval_id?: string;
  changes: MemberChange[];
}

export interface Message {
  id: string;
  request_id: string;
  kind: 'approval' | 'invitation' | 'result' | 'member_change' | 'personnel';
  request_kind: string;
  organization: string;
  side?: string;
  step_org_id: string;
  result_state?: string;
  created_at: string;
  read_at?: string;
  activity_id?: string;
  changes?: MemberChange[];
}
