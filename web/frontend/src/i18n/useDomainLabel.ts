import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';

export function useDomainLabel() {
  const { i18n } = useTranslation('domain');
  const labels = i18n.getResourceBundle(i18n.resolvedLanguage ?? i18n.language, 'domain');
  return useCallback((value: string) =>
    labels && Object.hasOwn(labels, value) ? String(labels[value]) : value, [labels]);
}
