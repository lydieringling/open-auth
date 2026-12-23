import { Activity, useState } from 'react';
import Alert from '@mui/material/Alert';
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
import { ApiError } from '../../api/client';
import { memberAuditPath, type MemberAuditEntry, type MemberChange } from '../../api/messages';
import CursorControls from '../../components/common/CursorControls';
import { Resource } from '../../components/common/Feedback';
import { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import DateTimeField from '../../components/forms/DateTimeField';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useCursorPage } from '../../hooks/useCursorPage';
import { canViewPersonnel, personalPersonnelPath } from '../../hooks/usePersonnelWorkspace';
import { useResource } from '../../hooks/useResource';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useActivityActionLabel } from '../../i18n/useMessageLabel';
import { useSession } from '../../router/session';
import { resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import { usePersonnelLabel } from './personnel/model';

const endpoint = '/profile/audit';
const categories = ['identity', 'credential', 'organization', 'permission', 'approval', 'status', 'personnel'] as const;

export default function MemberAudit({ id, listPath }: { id?: string; listPath: string }) {
  return <>
    <Activity mode={id ? 'hidden' : 'visible'}><AuditList listPath={listPath} /></Activity>
    {id && <Detail key={id} id={id} />}
  </>;
}

function AuditList({ listPath }: { listPath: string }) {
  const { t } = useTranslation('management');
  const actionLabel = useActivityActionLabel();
  const resultLabel = useMemberResultLabel();
  const { zone, format } = useAccountTime();
  const [category, setCategory] = useState('');
  const [fromInput, setFrom] = useState<LocalTime>({ value: '' });
  const [toInput, setTo] = useState<LocalTime>({ value: '' });
  const from = resolveLocalTime(fromInput, zone);
  const to = resolveLocalTime(toInput, zone);
  const reversed = Boolean(from && to && Date.parse(from) > Date.parse(to));
  const invalid = reversed || Boolean((fromInput.value && !from) || (toInput.value && !to));
  const params = new URLSearchParams({ ...(category && { category }), ...(from && { from }), ...(to && { to }) });
  const page = useCursorPage<MemberAuditEntry>(invalid ? null : endpoint + (params.size ? '?' + params : ''), 'limit');
  const cursorExpired = page.error instanceof ApiError && page.error.status === 400 && page.first;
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
    {cursorExpired ? <Alert severity="warning" action={<Button color="inherit" onClick={page.first}>{t('organizationSource.rosterFirstPage')}</Button>}>
      {t('workspace.cursorExpired')}
    </Alert> : !invalid && <Resource query={page}>{({ data }) => data.length ? <List key={page.pageKey} disablePadding tabIndex={0} aria-label={t('personalAudit.title')}
      sx={{ maxHeight: 'min(55dvh, 36rem)', overflowY: 'auto', scrollPaddingBlock: 1 }}>
      {data.map((entry) => {
        const actor = entry.actor_name || entry.actor_id || t('personalAudit.platformActor');
        const organization = entry.acting_org_name || entry.acting_org_id;
        const time = format(entry.occurred_at);
        return <ListItem key={entry.id} disablePadding divider>
          <ListItemButton component={Link} to={memberAuditPath(entry.id, listPath)}>
            <ListItemText primary={entry.changes.map((change) => actionLabel(change.action)).join(' · ')} secondary={<>
              <Box component="span" sx={{ display: 'block' }}>{organization ? t('personalAudit.summaryScope', { time, actor, organization })
                : t('personalAudit.summary', { time, actor })}</Box>
              <Box component="span" sx={{ display: 'block' }}>{t('personalAudit.summaryResult', {
                result: [...new Set(entry.changes.map((change) => resultLabel(change.result)))].join(' · '),
              })}</Box>
            </>} sx={{ overflowWrap: 'anywhere' }} />
          </ListItemButton>
        </ListItem>;
      })}
    </List> : <Alert severity="info">{t('personalAudit.empty')}</Alert>}</Resource>}
    {!invalid && !cursorExpired && <CursorControls {...page} />}
  </Section>;
}

function Detail({ id }: { id: string }) {
  const { t } = useTranslation('management');
  const { format } = useAccountTime();
  const { me } = useSession();
  const query = useResource<MemberAuditEntry>(endpoint + '/' + encodeURIComponent(id));
  return <Section title={t('personalAudit.detail')}>
    <Resource query={query} loadingShape="fields">{(entry) => <>
      <RecordFields fields={[
        { label: t('audit.time'), value: format(entry.occurred_at) },
        { label: t('personalAudit.actor'), value: entry.actor_name ?? entry.actor_id ?? t('personalAudit.platformActor') },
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
  const personnelLabel = usePersonnelLabel();
  const { format } = useAccountTime();
  const { me } = useSession();
  const actionLabel = useActivityActionLabel();
  const resultLabel = useMemberResultLabel();
  return <Stack spacing={2}>
    {changes.map((change, index) => <Box key={index}>
      <Typography variant="subtitle2" sx={{ overflowWrap: 'anywhere' }}>
        {actionLabel(change.action)}
        {change.label && ' · ' + (change.category === 'approval' ? label(change.label) : change.label)}
      </Typography>
      <RecordFields fields={[
        ...(change.registration_id ? [{ label: t('personalAudit.registration'), value: change.registration_id }] : []),
        { label: t('fields.state'), value: resultLabel(change.result) },
        ...(change.fields?.length ? [{ label: t('personalAudit.personnelFields'), value: change.fields.map(personnelLabel).join(' · ') }] : []),
        ...(change.effective_at ? [{
          label: t(['personnel_result', 'personnel_result_vacancy'].includes(change.action) && !change.applied_at ? 'personalAudit.plannedAt' : 'personalAudit.effectiveAt'),
          value: format(change.effective_at),
        }] : []),
        ...(change.applied_at ? [{ label: t('personalAudit.appliedAt'), value: format(change.applied_at) }] : []),
        ...(change.decision ? [{ label: t('approvals.columns.outcome'), value: [change.side ?? '', change.decision].filter(Boolean).map(label).join(' · ') }] : []),
        ...(change.before !== undefined || change.after !== undefined ? [
          { label: t('personalAudit.before'), value: activityValue(change, change.before) },
          { label: t('personalAudit.after'), value: activityValue(change, change.after) },
        ] : []),
      ]} />
    </Box>)}
    {canViewPersonnel(me) && changes.some(change => ['personnel_effective', 'personnel_position'].includes(change.action)) &&
      <Button component={Link} to={personalPersonnelPath} sx={{ alignSelf: 'flex-start' }}>{t('account.viewPersonnel')}</Button>}
  </Stack>;

  function activityValue(change: MemberChange, value?: string) {
    if (!value) return '—';
    if (change.category !== 'status' && change.category !== 'permission') return value;
    const values = t('personalAudit.values', { returnObjects: true });
    return Object.hasOwn(values, value) ? values[value as keyof typeof values] : label(value);
  }
}

function useMemberResultLabel() {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const values = t('personalAudit.results', { returnObjects: true });
  return (value: string) => {
    if (Object.hasOwn(values, value)) return values[value as keyof typeof values];
    const known = label(value);
    return known === value ? t('audit.unknownResult', { code: value }) : known;
  };
}
