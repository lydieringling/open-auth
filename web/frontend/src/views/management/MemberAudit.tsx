import { useState } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { memberAuditPath, type MemberAuditEntry, type MemberChange } from '../../api/messages';
import CursorControls from '../../components/common/CursorControls';
import { Resource } from '../../components/common/Feedback';
import { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import DateTimeField from '../../components/forms/DateTimeField';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useResource } from '../../hooks/useResource';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useActivityActionLabel } from '../../i18n/useMessageLabel';
import management from '../../i18n/zh-CN/management';
import { useSession } from '../../router/session';
import { resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';

const endpoint = '/profile/audit';
const categories = ['identity', 'credential', 'organization', 'permission', 'approval', 'status'] as const;

export default function MemberAudit({ id, listPath }: { id?: string; listPath: string }) {
  return id ? <Detail key={id} id={id} listPath={listPath} /> : <AuditList listPath={listPath} />;
}

function AuditList({ listPath }: { listPath: string }) {
  const { t } = useTranslation('management');
  const actionLabel = useActivityActionLabel();
  const { zone, format } = useAccountTime();
  const [category, setCategory] = useState('');
  const [fromInput, setFrom] = useState<LocalTime>({ value: '' });
  const [toInput, setTo] = useState<LocalTime>({ value: '' });
  const from = resolveLocalTime(fromInput, zone);
  const to = resolveLocalTime(toInput, zone);
  const reversed = Boolean(from && to && Date.parse(from) > Date.parse(to));
  const invalid = reversed || Boolean((fromInput.value && !from) || (toInput.value && !to));
  const params = new URLSearchParams({ ...(category && { category }), ...(from && { from }), ...(to && { to }) });
  const page = useCursorPage<MemberAuditEntry>(invalid ? null : endpoint + (params.size ? '?' + params : ''));
  return <Section title={t('personalAudit.title')}>
    <Box sx={{ display: 'grid', alignItems: 'start', gap: 1.5, gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 13rem), 1fr))' }}>
      <Field name="category" label={t('personalAudit.category')} select value={category} helperText=" "
        onChange={(event) => setCategory(event.target.value)} slotProps={{ select: { displayEmpty: true } }}>
        {option('', t('filters.all'))}{categories.map((value) => option(value, t(`personalAudit.categories.${value}`)))}
      </Field>
      <DateTimeField label={t('audit.from')} name="from" input={fromInput} onChange={setFrom} />
      <DateTimeField label={t('audit.to')} name="to" input={toInput} onChange={setTo} />
    </Box>
    {reversed && <Typography color="error">{t('personalAudit.rangeError')}</Typography>}
    {!invalid && <Resource query={page}>{({ data }) => data.length ? <List disablePadding>
      {data.map((entry) => <ListItem key={entry.id} disablePadding divider>
        <ListItemButton component={Link} to={memberAuditPath(entry.id, listPath)}>
          <ListItemText primary={entry.changes.map((change) => actionLabel(change.action)).join(' · ')}
            secondary={format(entry.occurred_at)} slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
        </ListItemButton>
      </ListItem>)}
    </List> : <Typography color="text.secondary">{t('personalAudit.empty')}</Typography>}</Resource>}
    <CursorControls {...page} />
  </Section>;
}

function Detail({ id, listPath }: { id: string; listPath: string }) {
  const { t } = useTranslation('management');
  const { format } = useAccountTime();
  const { me } = useSession();
  const query = useResource<MemberAuditEntry>(endpoint + '/' + encodeURIComponent(id));
  return <Section title={t('personalAudit.detail')} action={<Button component={Link} to={memberAuditPath(undefined, listPath)}>{t('personalAudit.back')}</Button>}>
    <Resource query={query} loadingShape="fields">{(entry) => <>
      <RecordFields fields={[
        { label: t('audit.time'), value: format(entry.occurred_at) },
        { label: t('audit.actor'), value: entry.actor_name ?? entry.actor_id ?? t('personalAudit.platformActor') },
        { label: t('personalAudit.actingOrganization'), value: entry.acting_org_name ?? entry.acting_org_id },
      ]} />
      <MemberChanges changes={entry.changes} />
      {entry.approval_id && me.kind !== 'cross_base' && <Button component={Link} to={'/account/requests/' + entry.approval_id}
        sx={{ alignSelf: 'flex-start' }}>{t('messages.openRequest')}</Button>}
    </>}</Resource>
  </Section>;
}

export function MemberChanges({ changes }: { changes: MemberChange[] }) {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const actionLabel = useActivityActionLabel();
  return <Stack spacing={2}>
    {changes.map((change, index) => <Box key={index}>
      <Typography variant="subtitle2" sx={{ overflowWrap: 'anywhere' }}>
        {actionLabel(change.action)}
        {change.label && ' · ' + (change.category === 'approval' ? label(change.label) : change.label)}
      </Typography>
      <RecordFields fields={[
        ...(change.registration_id ? [{ label: t('personalAudit.registration'), value: change.registration_id }] : []),
        { label: t('fields.state'), value: Object.hasOwn(management.personalAudit.results, change.result)
          ? t(`personalAudit.results.${change.result as keyof typeof management.personalAudit.results}`) : label(change.result) },
        ...(change.decision ? [{ label: t('approvals.columns.outcome'), value: [change.side ?? '', change.decision].filter(Boolean).map(label).join(' · ') }] : []),
        ...(change.before !== undefined || change.after !== undefined ? [
          { label: t('personalAudit.before'), value: activityValue(change, change.before) },
          { label: t('personalAudit.after'), value: activityValue(change, change.after) },
        ] : []),
      ]} />
    </Box>)}
  </Stack>;

  function activityValue(change: MemberChange, value?: string) {
    if (!value) return '—';
    if (change.category !== 'status' && change.category !== 'permission') return value;
    return Object.hasOwn(management.personalAudit.values, value)
      ? t(`personalAudit.values.${value as keyof typeof management.personalAudit.values}`) : label(value);
  }
}
