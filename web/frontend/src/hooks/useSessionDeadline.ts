import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';

type Threshold = 5 | 15;

export function useSessionDeadline(scope: string | undefined, deadline: string | undefined, page: string, recheck: () => void) {
  const [notice, setNotice] = useState<{ scope: string; page: string; minutes: Threshold }>();
  const seen = useRef<{ scope: string; minutes?: Threshold }>(undefined);
  const check = useEffectEvent(recheck);

  useEffect(() => {
    setNotice(undefined);
    const expires = Date.parse(deadline ?? '');
    if (!scope || !Number.isFinite(expires)) return;
    const key = 'open-auth.expiry-warning/' + scope;
    if (seen.current?.scope !== scope) {
      let previous: Threshold | undefined;
      try {
        const value = sessionStorage.getItem(key);
        if (value === '5') previous = 5;
        if (value === '15') previous = 15;
      } catch { /* keep the current-page state */ }
      seen.current = { scope, minutes: previous };
    }

    let timer: number | undefined;
    let expiryChecked = false;
    function calculate() {
      window.clearTimeout(timer);
      const remaining = expires - Date.now();
      if (remaining <= 0) {
        setNotice(undefined);
        if (!expiryChecked) { expiryChecked = true; check(); }
        return;
      }
      const minutes = remaining <= 300_000 ? 5 : remaining <= 900_000 ? 15 : undefined;
      const previous = seen.current?.minutes;
      if (!document.hidden && minutes !== undefined && (previous === undefined || minutes < previous) && scope) {
        setNotice({ scope, page, minutes });
      }
      timer = window.setTimeout(calculate, remaining - (minutes === 5 ? 0 : minutes === 15 ? 300_000 : 900_000));
    }

    const onVisible = () => { if (document.visibilityState === 'visible') calculate(); };
    document.addEventListener('visibilitychange', onVisible);
    calculate();
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [deadline, scope, page]);

  const minutes = notice?.scope === scope && notice?.page === page ? notice.minutes : undefined;
  const presented = useCallback(() => {
    if (!scope || !minutes || document.hidden) return;
    seen.current = { scope, minutes };
    try { sessionStorage.setItem('open-auth.expiry-warning/' + scope, String(minutes)); }
    catch { /* keep the current-page state */ }
  }, [scope, minutes]);
  return { minutes, presented, dismiss: () => setNotice(undefined) };
}
