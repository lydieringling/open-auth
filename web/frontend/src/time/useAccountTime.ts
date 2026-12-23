import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { useSessionState } from '../router/session';
import { displayTimeZone } from './calendar';

export function useAccountTime() {
  const { i18n } = useTranslation();
  const state = useSessionState();
  const preference = state.status === 'authenticated' ? state.session.me.time_zone : undefined;
  const language = i18n.resolvedLanguage ?? i18n.language;
  return useMemo(() => {
    const zone = displayTimeZone(preference);
    const dateTime = new Intl.DateTimeFormat(language, {
      timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit',
      hour: '2-digit', minute: '2-digit', second: '2-digit', timeZoneName: 'shortOffset',
    });
    return { zone, format: (value?: string) => {
      const instant = value ? new Date(value) : undefined;
      return instant && Number.isFinite(instant.getTime()) ? dateTime.format(instant) : '—';
    } };
  }, [preference, language]);
}
