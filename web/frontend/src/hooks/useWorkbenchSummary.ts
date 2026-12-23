import { useCallback, useSyncExternalStore } from 'react';
import { get, workbenchChangedEvent } from '../api/client';
import { useDashboardIdentity } from '../router/session';

type SummaryScope = 'personal' | 'organization' | 'system';
type Count = 'personnel_actionable' | 'requests_pending' | 'approvals_actionable' | 'activations_actionable' | 'members_direct'
  | 'children_organizations' | 'duties_active' | 'organizations_active' | 'accounts_active'
  | 'registrations_active' | 'pending_base_invitations';

interface WorkbenchSummary {
  scope: { kind: SummaryScope; acting_org_id?: string; name?: string };
  counts: Partial<Record<Count, number>>;
  generated_at: string;
}

interface Snapshot {
  loading: boolean;
  data?: WorkbenchSummary;
  error?: unknown;
}

interface Subscription {
  listeners: Set<() => void>;
  snapshot: Snapshot;
  refresh: () => void;
  dispose: () => void;
}

const empty: Snapshot = { loading: false };
const loading: Snapshot = { loading: true };
const subscriptions = new Map<string, Subscription>();

function subscribe(key: string, path: string, listener: () => void) {
  let entry = subscriptions.get(key);
  if (!entry) {
    const listeners = new Set<() => void>();
    let controller: AbortController | undefined;
    const publish = (snapshot: Snapshot) => {
      source.snapshot = snapshot;
      for (const notify of listeners) notify();
    };
    const refresh = () => {
      controller?.abort();
      const next = new AbortController();
      controller = next;
      publish({ loading: true, data: source.snapshot.data });
      void get<WorkbenchSummary>(path, next.signal).then(
        (data) => { if (!next.signal.aborted) publish({ loading: false, data }); },
        (error: unknown) => { if (!next.signal.aborted) publish({ loading: false, error }); },
      );
    };
    const source: Subscription = {
      listeners, snapshot: loading, refresh,
      dispose: () => {
        controller?.abort();
        window.removeEventListener('focus', refresh);
        window.removeEventListener(workbenchChangedEvent, refresh);
        subscriptions.delete(key);
      },
    };
    entry = source;
    subscriptions.set(key, entry);
    window.addEventListener('focus', refresh);
    window.addEventListener(workbenchChangedEvent, refresh);
    refresh();
  }
  const current = entry;
  current.listeners.add(listener);
  return () => {
    current.listeners.delete(listener);
    if (!current.listeners.size) current.dispose();
  };
}

export function useWorkbenchSummary(scope: SummaryScope | null, org?: string) {
  const me = useDashboardIdentity()?.me;
  const allowed = me && me.kind !== 'cross_base' && scope && (scope !== 'system' || me.system_admin)
    && (scope !== 'organization' || me.duties.some((duty) => duty.organization_id === org));
  const path = allowed && scope && '/management/summary?' + new URLSearchParams({ scope, ...(scope === 'organization' && org ? { acting_org_id: org } : {}) });
  const key = me && path ? me.id + '/' + me.navigation_scope + '/' + path : null;
  const listen = useCallback((listener: () => void) => key && path ? subscribe(key, path, listener) : () => {}, [key, path]);
  const snapshot = useCallback(() => key ? subscriptions.get(key)?.snapshot ?? loading : empty, [key]);
  const state = useSyncExternalStore(listen, snapshot);
  const reload = useCallback(() => { if (key) subscriptions.get(key)?.refresh(); }, [key]);
  return { ...state, reload };
}
