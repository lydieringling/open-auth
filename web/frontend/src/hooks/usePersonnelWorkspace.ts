import { createContext, useContext, useEffect, useEffectEvent, useLayoutEffect, useRef } from 'react';
import { workbenchChangedEvent } from '../api/client';
import type { Me } from '../api/management';
import { useResource } from './useResource';
import { isPersonnelPath, personnelPath } from '../router/personnelRoutes';

export interface PersonnelScope {
  base_id: string;
  grant_id?: string;
  duty_id?: string;
  org_id?: string;
}

export interface PersonnelGrant {
  id: string;
  base_id: string;
  account_id: string;
  role: string;
  authority_id: string;
  scope: { fields: string[]; delegate?: string[]; org_id?: string; include_children: boolean };
  from: string;
  until?: string;
  version: string;
}

export interface PersonnelWorkspace {
  base_id: string;
  grants: PersonnelGrant[];
  duties: PersonnelScope[];
}

export { personnelPath } from '../router/personnelRoutes';
export const personalPersonnelPath = '/account?view=personnel';

export function canViewPersonnel(me?: Me) {
  return me?.kind === 'standard' && !me.system_admin;
}

export function hasPersonnelRole(workspace?: PersonnelWorkspace) {
  return Boolean(workspace?.grants?.length || workspace?.duties?.length);
}

export function usePersonnelWorkspaceResource(me: Me | undefined, pathname: string) {
  const scope = canViewPersonnel(me) ? me?.navigation_scope : undefined;
  const route = isPersonnelPath(pathname) ? personnelPath : pathname;
  const query = useResource<PersonnelWorkspace>(scope ? '/personnel/workspace' : null, undefined,
    scope ? scope + ':' + route : undefined);
  const refresh = useEffectEvent(query.reload);
  const previousPath = useRef(pathname);
  useEffect(() => {
    if (scope && pathname !== previousPath.current && isPersonnelPath(pathname) && isPersonnelPath(previousPath.current)) refresh();
    previousPath.current = pathname;
  }, [scope, pathname]);
  const previous = useRef<{ scope: string; data: PersonnelWorkspace }>(undefined);

  // Keep the verified session's frame stable during route checks. The protected
  // page consumes only the resource for the current route and session.
  useLayoutEffect(() => {
    if (!scope || query.error || previous.current?.scope !== scope) previous.current = undefined;
    if (scope && query.data) previous.current = { scope, data: query.data };
  }, [scope, query.data, query.error]);

  useEffect(() => {
    if (!scope) return;
    const reload = () => refresh();
    window.addEventListener('focus', reload);
    window.addEventListener(workbenchChangedEvent, reload);
    return () => {
      window.removeEventListener('focus', reload);
      window.removeEventListener(workbenchChangedEvent, reload);
    };
  }, [scope]);

  useEffect(() => {
    const now = Date.now();
    const boundaries = (query.data?.grants ?? []).map((grant) => Date.parse(grant.until ?? ''))
      .filter((boundary) => boundary > now);
    if (!boundaries.length) return;
    const wait = Math.min(...boundaries) - now;
    if (wait >= 2_147_483_647) return;
    const timer = window.setTimeout(() => refresh(), wait + 100);
    return () => window.clearTimeout(timer);
  }, [query.data]);

  const navigationData = query.data ?? (query.loading && previous.current?.scope === scope ? previous.current?.data : undefined);
  return { ...query, navigationData };
}

export const PersonnelWorkspaceContext = createContext<ReturnType<typeof usePersonnelWorkspaceResource>>({
  path: null, loading: false, reload: () => {}, lastData: undefined, navigationData: undefined,
});

export function usePersonnelWorkspace() {
  return useContext(PersonnelWorkspaceContext);
}
