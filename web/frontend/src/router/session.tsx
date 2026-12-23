import { createContext, useContext, useEffect, useEffectEvent, useRef, useState } from 'react';
import { matchPath, Outlet, useLocation } from 'react-router';
import { ApiError, sessionExpiredEvent } from '../api/client';
import type { Me, Profile } from '../api/management';
import { useResource } from '../hooks/useResource';
import { isPersonnelPath, personnelPath } from './personnelRoutes';
import useMailCode from '../hooks/useMailCode';
import { useSessionDeadline } from '../hooks/useSessionDeadline';

interface Session {
  me: Me;
  profile: ReturnType<typeof useResource<Profile>>;
  deadline: ReturnType<typeof useSessionDeadline>;
  actingOrgId?: string;
  emailCode: string;
  reload: () => void;
  savedTimeZone: (zone: string, version?: string) => void;
}

type DashboardIdentity = Pick<Session, 'me' | 'profile' | 'actingOrgId'>;

type SessionState =
  | { status: 'checking'; previous?: DashboardIdentity }
  | { status: 'anonymous' }
  | { status: 'unavailable'; error: unknown; retry: () => void }
  | { status: 'authenticated'; session: Session };

const SessionContext = createContext<SessionState>({ status: 'checking' });
const selectionKey = 'open-auth.acting-organization';

function readSelection() {
  try { return sessionStorage.getItem(selectionKey) ?? ''; }
  catch { return ''; }
}

export function useSessionState() {
  return useContext(SessionContext);
}

// Only the persistent frame may display the previous identity during a path check.
// Protected outlets still require a newly authenticated session via useSession().
export function useDashboardIdentity(): DashboardIdentity | undefined {
  const state = useSessionState();
  if (state.status === 'authenticated') return state.session;
  if (state.status === 'checking') return state.previous;
}

export function useSession() {
  const state = useSessionState();
  if (state.status !== 'authenticated') throw new Error('An authenticated platform session is required.');
  return state.session;
}

export function PlatformSession() {
  const { pathname, key } = useLocation();
  const browsing = matchPath('/account/organizations/*', pathname);
  const personnel = isPersonnelPath(pathname);
  const current = useResource<Me>('/management/me', undefined, browsing ? '/account/organizations' : personnel ? personnelPath : pathname);
  const lastPath = useRef(pathname);
  const verify = useEffectEvent(() => current.reload());
  useEffect(() => {
    if (lastPath.current !== pathname && (browsing && matchPath('/account/organizations/*', lastPath.current) ||
      personnel && isPersonnelPath(lastPath.current))) verify();
    lastPath.current = pathname;
  }, [pathname, browsing, personnel]);
  const emailCode = useMailCode(pathname === '/credentials/email');
  const [expired, setExpired] = useState(false);
  const [timeZone, setTimeZone] = useState<{ zone: string; version: string; scope: string }>();
  const me = current.data;
  const [selection, setSelection] = useState(readSelection);
  const fromPath = matchPath('/orgs/:actingOrgId/*', pathname)?.params.actingOrgId?.toLowerCase();
  const previous = current.lastData;
  const scope = (me ?? previous)?.navigation_scope;
  const prefix = scope ? scope + '/' : undefined;
  const remembered = prefix && selection.startsWith(prefix) ? selection.slice(prefix.length) : undefined;
  const hasDuty = (id?: string) => me?.duties.some((duty) => duty.organization_id === id);
  const actingOrgId = hasDuty(fromPath) ? fromPath : hasDuty(remembered) ? remembered : undefined;
  const anonymous = expired || (current.error instanceof ApiError && current.error.status === 401);
  const profileOwner = anonymous || current.error ? undefined : me ?? current.lastData;
  const profile = useResource<Profile>(profileOwner ? '/profile' : null, undefined, profileOwner?.navigation_scope);
  const profileVersion = useRef<typeof profileOwner>(undefined);
  const refreshProfile = useEffectEvent(() => {
    if (profileOwner && profileVersion.current?.navigation_scope === profileOwner.navigation_scope &&
      profileVersion.current.version !== profileOwner.version) profile.reload();
    profileVersion.current = profileOwner;
  });
  useEffect(() => {
    refreshProfile();
  }, [profileOwner?.navigation_scope, profileOwner?.version]);
  const deadline = useSessionDeadline(profileOwner?.navigation_scope, profileOwner?.session_expires_at, key, current.reload);

  useEffect(() => {
    if (!me && !anonymous) return;
    const next = !anonymous && prefix && actingOrgId ? prefix + actingOrgId : '';
    setSelection(next);
    try {
      if (next) sessionStorage.setItem(selectionKey, next);
      else sessionStorage.removeItem(selectionKey);
    } catch {
      // The current tab can still keep the selection in memory.
    }
  }, [actingOrgId, anonymous, me, prefix]);

  const recheckSession = useEffectEvent(() => {
    if (me) current.reload();
  });
  useEffect(() => {
    const recheck = () => recheckSession();
    const expire = () => setExpired(true);
    window.addEventListener('focus', recheck);
    window.addEventListener(sessionExpiredEvent, expire);
    return () => {
      window.removeEventListener('focus', recheck);
      window.removeEventListener(sessionExpiredEvent, expire);
    };
  }, []);

  let state: SessionState = { status: 'checking', previous: previous && {
    me: previous, profile, actingOrgId: remembered,
  } };
  if (anonymous) {
    state = { status: 'anonymous' };
  } else if (me) {
    state = {
      status: 'authenticated',
      session: {
        me: timeZone?.scope === me.navigation_scope && BigInt(timeZone.version) > BigInt(me.version)
          ? { ...me, time_zone: timeZone.zone } : me,
        profile,
        deadline,
        actingOrgId,
        emailCode,
        reload: current.reload,
        savedTimeZone: (zone, version) => {
          if (version) setTimeZone({ zone, version, scope: me.navigation_scope });
          current.reload();
        },
      },
    };
  } else if (current.error) {
    state = { status: 'unavailable', error: current.error, retry: current.reload };
  }

  return <SessionContext.Provider value={state}><Outlet /></SessionContext.Provider>;
}
