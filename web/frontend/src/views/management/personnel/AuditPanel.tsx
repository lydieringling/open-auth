import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Divider from '@mui/material/Divider';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import type { AuditEntry } from '../../../api/management';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import Section from '../../../components/common/Section';
import Field from '../../../components/forms/Field';
import { useActivityActionLabel } from '../../../i18n/useMessageLabel';
import { usePersonnelPage, useScopeError } from './api';
import { Instant } from './Presentation';
import type { PersonnelPanelProps } from './panel';

export function AuditPanel({ scope, refresh, onPermissionLost }: PersonnelPanelProps) {
  const { t } = useTranslation('personnel');
  const { t: management } = useTranslation('management');
  const label = useActivityActionLabel();
  const [search, setSearch] = useState('');
  const [revision, setRevision] = useState(0);
  const query = usePersonnelPage<AuditEntry>(scope, 'audit', { search }, true, refresh, revision);
  useScopeError(query.error, onPermissionLost);
  const options = Object.keys(management('personalAudit.actions', { returnObjects: true }))
    .filter(key => key.startsWith('personnel_') || key.startsWith('stream_personnel_'));
  return <Section title={t('workspace.audit')}>
    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}
      sx={{ alignItems: { xs: 'flex-start', sm: 'flex-end' } }}>
      <Field select label={management('audit.action')} value={search || 'all'} onChange={event => setSearch(event.target.value === 'all' ? '' : event.target.value)}>
        <MenuItem value="all">{t('lookup.allActions')}</MenuItem>
        {options.map(key => <MenuItem key={key} value={key}>{label(key)}</MenuItem>)}
      </Field>
      <Button variant="outlined" sx={{ flexShrink: 0, minHeight: 40 }} onClick={() => {
        setSearch('');
        setRevision(value => value + 1);
      }}>{t('lookup.reset')}</Button>
    </Stack>
    <Stack ref={query.listStart} spacing={1.5} divider={<Divider />} sx={{ overflowWrap: 'anywhere' }}>
      <Resource query={query}>{({ data }) => data.length ? data.map(row => <Stack key={row.id} spacing={0.5}>
        <Typography variant="subtitle2">{label(row.action)} · {management(`audit.outcomes.${row.outcome}`)} · <Instant value={row.occurred_at} /></Typography>
        {row.actor_id && <Typography variant="body2">{management('audit.actor')} · {row.actor_id}</Typography>}
        {row.subject_id && <Typography variant="body2">{management('audit.subject')} · {row.subject_id}</Typography>}
        {row.registration_id && <Typography variant="body2">{management('audit.registration')} · {row.registration_id}</Typography>}
        {row.request_id && <Typography variant="caption" color="text.secondary">{t('lookup.auditRequest')} · {row.request_id}</Typography>}
        <Typography variant="caption" color="text.secondary">{row.result_code} · {row.operation_id ?? row.id}</Typography>
      </Stack>) : <Alert severity="info">{t('lookup.empty')}</Alert>}</Resource>
    </Stack>
    <CursorControls {...query} />
  </Section>;
}
