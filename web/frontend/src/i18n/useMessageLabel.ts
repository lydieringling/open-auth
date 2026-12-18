import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import type { Message } from '../api/messages';
import { useDomainLabel } from './useDomainLabel';

export function useActivityActionLabel() {
  const { t, i18n } = useTranslation('management');
  return useCallback((action: string, fallback?: string) => {
    const labels = i18n.getResource(i18n.resolvedLanguage ?? i18n.language, 'management', 'personalAudit.actions');
    if (labels && Object.hasOwn(labels, action)) return String(labels[action]);
    return fallback ?? t('audit.unknownAction', { code: action });
  }, [t, i18n]);
}

export function useMessageLabel() {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const actionLabel = useActivityActionLabel();
  return (message: Message): string => {
    if (message.kind !== 'member_change') {
      return t(`messages.${message.kind}`, { kind: label(message.request_kind), organization: message.organization });
    }
    const changes = message.changes ?? [];
    if (changes.length === 1) {
      return actionLabel(changes[0].action, t('messages.memberChange'));
    }
    return changes.length ? t('messages.memberChanges', { count: changes.length }) : t('messages.memberChange');
  };
}
