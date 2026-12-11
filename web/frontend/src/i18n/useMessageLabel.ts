import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import type { Message } from '../api/messages';
import { useDomainLabel } from './useDomainLabel';
import management from './zh-CN/management';

export function useActivityActionLabel() {
  const { t } = useTranslation('management');
  return useCallback((action: string, fallback = action) => Object.hasOwn(management.personalAudit.actions, action)
    ? t(`personalAudit.actions.${action as keyof typeof management.personalAudit.actions}`)
    : fallback, [t]);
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
