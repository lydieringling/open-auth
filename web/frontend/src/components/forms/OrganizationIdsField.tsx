import { useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { isRecordId } from '../../router/workspaceContext';
import Field from './Field';

export function parseOrganizationIds(value: string) {
  return value.trim().split(/[\s,，]+/).filter(Boolean);
}

export default function OrganizationIdsField({ name, label, value, onChange, required, helperText }: {
  name: string; label: string; value: string; onChange: (value: string) => void; required?: boolean; helperText?: string;
}) {
  const { t } = useTranslation('management');
  const ids = parseOrganizationIds(value);
  const invalid = Boolean(required && value && !ids.length) || ids.length > 64 || ids.some((id) => !isRecordId(id)) ||
    new Set(ids.map((id) => id.toLowerCase())).size !== ids.length;
  const message = invalid ? t('sharing.invalidOrganizations') : '';
  const input = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => { input.current?.setCustomValidity(message); }, [message]);
  return <Field name={name} label={label} multiline minRows={2} value={value} required={required} error={invalid}
    inputRef={input} onChange={(event) => onChange(event.target.value)} helperText={message || helperText || t('sharing.organizationsHint')} />;
}
