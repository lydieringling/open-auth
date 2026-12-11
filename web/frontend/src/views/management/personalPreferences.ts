type GuideStep = 'profile' | 'organization' | 'applications';

function preference(account: string, kind: 'guide' | 'applications') {
  const key = `open-auth.${kind}.${account}`;
  return {
    read(): unknown {
      try { return JSON.parse(localStorage.getItem(key) ?? 'null'); }
      catch { return null; }
    },
    write(value: unknown) {
      try { localStorage.setItem(key, JSON.stringify(value)); }
      catch { /* Preferences can still be used in the current page. */ }
    },
  };
}

export function guideProgress(account: string): Set<GuideStep> {
  const stored = preference(account, 'guide').read();
  return new Set(Array.isArray(stored) ? stored.filter((step): step is GuideStep =>
    step === 'profile' || step === 'organization' || step === 'applications') : []);
}

export function completeGuideStep(account: string, step: GuideStep) {
  const completed = guideProgress(account);
  if (!completed.has(step)) preference(account, 'guide').write([...completed, step]);
}

interface ApplicationPreferences {
  favorites: string[];
  recent: Record<string, number>;
}

export function applicationPreferences(account: string): ApplicationPreferences {
  const value = preference(account, 'applications').read();
  if (!value || typeof value !== 'object') return { favorites: [], recent: {} };
  const { favorites, recent } = value as Partial<ApplicationPreferences>;
  return {
    favorites: Array.isArray(favorites) ? favorites.filter((id): id is string => typeof id === 'string') : [],
    recent: recent && typeof recent === 'object' && !Array.isArray(recent) ?
      Object.fromEntries(Object.entries(recent).filter(([, time]) => Number.isFinite(time))) : {},
  };
}

export function saveApplicationFavorites(account: string, favorites: string[]) {
  preference(account, 'applications').write({ ...applicationPreferences(account), favorites });
}

export function recordApplicationLaunch(account: string, id: string) {
  const current = applicationPreferences(account);
  preference(account, 'applications').write({ ...current, recent: { ...current.recent, [id]: Date.now() } });
}
