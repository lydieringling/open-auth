import { EMPTY_ID, type Me } from '../api/management';
import { isRecordId, orgPath } from './workspaceContext';
import { isPersonnelPath, personnelPagePath, personnelPath, readPersonnelLocation } from './personnelRoutes';

type QueryRules = Record<string, readonly string[] | 'id'>;

const organizationActions = ['rename', 'archive'];
const memberActions = ['removeMember', 'assign', 'status', 'renameAccount', 'activate', 'reset', 'change', 'hireDate'];
const workDecisions = ['approve', 'reject'];
const personalDecisions = ['accept', 'withdraw'];
const audit: QueryRules = { operation: 'id', task: 'id', tab: ['personal'], record: 'id' };
const approvals: QueryRules = { kind: ['register', 'join', 'transfer', 'assign_child', 'leave', 'resign', 'bootstrap'],
  state: ['actionable', 'all', 'pending', 'approved', 'rejected', 'withdrawn', 'expired', 'invalid'] };
const activations: QueryRules = { state: ['all', 'needs_action', 'mail_pending', 'awaiting_recipient'] };
const fixed: Record<string, QueryRules> = {
  '/account': { view: ['profile', 'security', 'personnel'], section: ['messages', 'audit'], message: 'id', record: 'id', unread: ['true'] },
  '/account/audit': { record: 'id' },
  '/account/messages': { kind: ['approval', 'invitation', 'result', 'member_change', 'personnel'], unread: ['true'] },
  '/account/applications': { notice: ['restricted'] },
  '/account/requests': { action: ['create'] },
  '/system/accounts': { action: ['create'] },
  '/system/organizations': { action: ['create'], node: 'id' },
  '/system/registrations': { action: ['create'] },
  '/audit': audit,
  '/system/audit': audit,
  '/system/approvals': approvals,
  '/system/approvals/accounts': activations,
  '/organizations': { org: 'id', account: 'id', scope: 'id', action: [...organizationActions, ...memberActions] },
  '/applications': { app: 'id', source: 'id', view: ['settings', 'sources'], action: ['revoke'] },
  '/approvals': { request: 'id', side: ['', 'target', 'source', 'superior', 'system'], decision: [...workDecisions, ...personalDecisions] },
};
const dynamic: [RegExp, QueryRules][] = [
  [/^\/orgs\/[^/]+\/audit$/, audit],
  [/^\/orgs\/[^/]+\/approvals$/, approvals],
  [/^\/orgs\/[^/]+\/approvals\/accounts$/, activations],
  [/^\/account\/requests\/[^/]+$/, { decision: personalDecisions }],
  [/^\/(orgs\/[^/]+|system)\/approvals\/[^/]+\/[^/]+$/, { decision: workDecisions }],
  [/^\/orgs\/[^/]+$/, { action: ['rename', 'create'] }],
  [/^\/orgs\/[^/]+\/children\/[^/]+$/, { action: [...organizationActions, 'duty'] }],
  [/^\/system\/organizations\/[^/]+$/, { action: [...organizationActions, 'create'] }],
  [/^\/(orgs|system\/organizations)\/[^/]+\/members$/, { action: ['create', 'add'] }],
  [/^\/(orgs|system\/organizations)\/[^/]+\/duties$/, { action: ['change'] }],
  [/^\/orgs\/[^/]+\/grants\/[^/]+$/, { action: ['grant'] }],
  [/^\/(orgs\/[^/]+\/members|system\/organizations\/[^/]+\/members)\/[^/]+$/, { action: memberActions }],
  [/^\/system\/accounts\/[^/]+$/, { action: [...memberActions, 'alias'] }],
  [/^\/system\/registrations\/[^/]+$/, { view: ['settings', 'lifecycle', 'delivery', 'directory', 'sources'] }],
  [/^\/(orgs\/[^/]+\/grants|system\/registrations)\/[^/]+\/sources\/[^/]+$/, { action: ['revoke'] }],
];

export function loginDestination(path: string, search: string) {
  if (isPersonnelPath(path)) {
    const location = readPersonnelLocation(path, search);
    return location ? personnelPagePath(location.page, location.selection) : personnelPath;
  }
  const rules = fixed[path] ?? dynamic.find(([pattern]) => pattern.test(path))?.[1] ?? {};
  const params = new URLSearchParams(search);
  const target = new URLSearchParams();
  for (const [key, rule] of Object.entries(rules)) {
    const value = params.get(key);
    if (value === null || params.getAll(key).length !== 1) continue;
    const valid = rule === 'id' ? isRecordId(value) || (key === 'scope' && value === EMPTY_ID) : rule.includes(value);
    if (valid) target.set(key, value);
  }
  if (path === '/account') {
    if (target.has('view') && target.size !== 1) return path;
    if (target.get('section') !== 'messages') { target.delete('unread'); target.delete('message'); }
    if (target.get('section') !== 'audit') target.delete('record');
  }
  return target.size ? path + '?' + target : path;
}

export function defaultWorkspace(me: Me) {
  if (me.kind === 'cross_base') return '/account/applications';
  if (me.system_admin) return '/system';
  const duties = [...new Set(me.duties.map((duty) => duty.organization_id))];
  if (duties.length > 1) return '/orgs';
  return duties.length === 1 ? orgPath(duties[0]) : '/account';
}
