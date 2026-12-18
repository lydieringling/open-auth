import Chip from '@mui/material/Chip';
import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import {
  EMPTY_ID, scoped, type OrganizationDetail, type PositionCatalog, type PositionEntry, type RosterRelationship,
} from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import DateTimeField from '../../components/forms/DateTimeField';
import Field from '../../components/forms/Field';
import { NoteField, option } from '../../components/forms/managementFields';
import MutationForm, { text } from '../../components/forms/MutationForm';
import OrganizationSelect, { organizationCandidates } from '../../components/forms/OrganizationSelect';
import { useResource } from '../../hooks/useResource';
import { defaultTimeZone, resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';

export function RosterVisibilityForm({ organization, refresh }: { organization: OrganizationDetail; refresh: () => void }) {
  const { t } = useTranslation('management');
  const [editing, setEditing] = useState(false);
  return <Section title={t('organizationSource.visibility')}
    action={<Button onClick={() => setEditing((value) => !value)}>{t(editing ? 'organizationSource.closeForm' : 'organizationSource.edit')}</Button>}>
    <Typography>{t(organization.roster_open ? 'organizationSource.listOpen' : 'organizationSource.listLimited')}</Typography>
    {editing && <MutationForm key={organization.version} endpoint={'/management/organizations/' + organization.id + '/roster-visibility'}
      action={t('organizationSource.saveVisibility')} lookupReceipt onConflict={refresh}
      fields={(data) => ({ roster_open: text(data, 'visibility') === 'open', expected_version: organization.version, reason: text(data, 'reason') })}
      onSuccess={() => { setEditing(false); refresh(); }}>
      <Field select name="visibility" label={t('organizationSource.visibility')} defaultValue={organization.roster_open ? 'open' : 'limited'}>
        {option('limited', t('organizationSource.listLimited'))}
        {option('open', t('organizationSource.listOpen'))}
      </Field>
      <NoteField />
    </MutationForm>}
  </Section>;
}

const catalogPath = (org: string) => '/management/organizations/' + org + '/positions';

export function PositionDictionary({ base }: { base: string }) {
  const { t } = useTranslation('management');
  const query = useResource<PositionCatalog>(catalogPath(base));
  const [search, setSearch] = useState('');
  const needle = search.trim().toLowerCase();
  const visible = query.data?.entries.filter(({ code, name }) =>
    [code, name].some(value => value.toLowerCase().includes(needle))) ?? [];
  const [editing, setEditing] = useState<string>();
  const finish = () => { setEditing(undefined); query.reload(); };
  return <Section title={t('organizationSource.dictionary')}
    action={query.data?.can_edit && <Button onClick={() => setEditing(editing === 'new' ? undefined : 'new')}>{t('organizationSource.addPosition')}</Button>}>
    <Resource query={query} loadingShape="fields">{(catalog) => <>
      <Field type="search" label={t('organizationSource.positionSearch')} value={search} onChange={event => setSearch(event.target.value)} />
      {editing === 'new' && <DictionaryForm path={catalogPath(base)} onSaved={finish} onConflict={query.reload} />}
      {!visible.length && <Alert severity="info">{t(needle ? 'organizationSource.noMatch' : 'organizationSource.emptyDictionary')}</Alert>}
      <Stack sx={{ maxHeight: '52dvh', overflowY: 'auto' }} spacing={1}>
      {visible.map((position) => <Stack key={position.id} spacing={1} sx={{ borderTop: 1, borderColor: 'divider', pt: 1 }}>
        <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
          <Typography sx={{ overflowWrap: 'anywhere', minWidth: 0, flex: 1 }}>{position.code} · {position.name}</Typography>
          {catalog.can_edit && <Button onClick={() => setEditing(editing === position.id ? undefined : position.id)}>
            {t(editing === position.id ? 'organizationSource.closeForm' : 'organizationSource.edit')}
          </Button>}
          <Chip size="small" color={position.enabled ? 'success' : 'default'}
            label={t(position.enabled ? 'organizationSource.enabled' : 'organizationSource.disabled')} />
        </Stack>
        {editing === position.id && <DictionaryForm key={position.version} path={catalogPath(base)} position={position} onSaved={finish} onConflict={query.reload} />}
      </Stack>)}
      </Stack>
    </>}</Resource>
  </Section>;
}

function DictionaryForm({ path, position, onSaved, onConflict }: {
  path: string; position?: PositionEntry; onSaved: () => void; onConflict: () => void;
}) {
  const { t } = useTranslation('management');
  return <MutationForm endpoint={path} action={t('organizationSource.savePosition')} lookupReceipt onSuccess={onSaved} onConflict={onConflict}
    fields={(data) => ({ position_id: position?.id ?? EMPTY_ID, expected_version: position?.version ?? '0',
      name: text(data, 'name'), code: position ? '' : text(data, 'code'), enabled: data.has('enabled'), reason: text(data, 'reason') })}>
    {!position && <Field name="code" label={t('organizationSource.positionCode')} required
      slotProps={{ htmlInput: { maxLength: 32, pattern: '[A-Za-z0-9][A-Za-z0-9._\\-]{0,31}' } }} />}
    <Field name="name" label={t('organizationSource.positionName')} defaultValue={position?.name} required slotProps={{ htmlInput: { maxLength: 160 } }} />
    <FormControlLabel control={<Checkbox name="enabled" defaultChecked={position?.enabled ?? true} />} label={t('organizationSource.enabled')} />
    <NoteField />
  </MutationForm>;
}

export function MemberHistory({ org, member, canBackfill }: { org: string; member: string; canBackfill: boolean }) {
  const { t } = useTranslation('management');
  const [date, setDate] = useState('');
  const [businessZone, setBusinessZone] = useState(defaultTimeZone);
  const [filter, setFilter] = useState<Record<string, string>>({});
  const [editing, setEditing] = useState<string>();
  const query = useResource<RosterRelationship[]>(scoped('accounts/' + member + '/membership-history', org, filter));
  const finish = () => { setEditing(undefined); query.reload(); };
  return <Section title={t('organizationSource.history')}
    action={canBackfill && <Button onClick={() => setEditing(editing === 'backfill' ? undefined : 'backfill')}>
      {t(editing === 'backfill' ? 'organizationSource.closeForm' : 'organizationSource.backfill')}
    </Button>}>
    <Stack component="form" direction={{ xs: 'column', sm: 'row' }} useFlexGap sx={{ gap: 1, alignItems: { sm: 'end' } }}
      onSubmit={(event) => {
        event.preventDefault();
        setEditing(undefined);
        setFilter(date && businessZone ? { on: date, time_zone: businessZone.trim() } : {});
      }}>
      <Field name="day" label={t('organizationSource.asOfDate')} type="date" value={date} onChange={(event) => setDate(event.target.value)} />
      <Field name="businessZone" label={t('organizationSource.businessZone')} value={businessZone}
        onChange={(event) => setBusinessZone(event.target.value)} required={Boolean(date)} />
      <Button type="submit" variant="outlined" sx={{ flexShrink: 0, whiteSpace: 'nowrap' }}>
        {t('organizationSource.query')}
      </Button>
    </Stack>
    {editing === 'backfill' && <HistoryForm org={org} member={member} refresh={query.reload} onSaved={finish} />}
    <Resource query={query} loadingShape="fields">{(relations) => relations.length ? relations.map((relation) => (
      <Relationship key={relation.id} relation={relation} member={member} readOnly={Boolean(filter.on)}
        editing={editing} onEdit={setEditing} onSaved={finish} refresh={query.reload} />
    )) : <Alert severity="info">{t('organizationSource.emptyHistory')}</Alert>}</Resource>
  </Section>;
}

function Relationship({ relation, member, readOnly, editing, onEdit, onSaved, refresh }: {
  relation: RosterRelationship; member: string; readOnly: boolean; editing?: string;
  onEdit: (mode?: string) => void; onSaved: () => void; refresh: () => void;
}) {
  const { t } = useTranslation('management');
  const { format } = useAccountTime();
  const latest = relation.revisions[0];
  // Dated responses already contain only assignments effective at that instant.
  const assigned = readOnly ? relation.positions[0] : relation.positions.find((position) => !position.valid_until);
  const positionName = readOnly ? assigned?.assigned_name : assigned?.name;
  const positionKey = relation.id + '/position';
  const historyKey = relation.id + '/history';
  const toggle = (key: string) => onEdit(editing === key ? undefined : key);
  return <Stack spacing={1.5} sx={{ borderTop: 1, borderColor: 'divider', pt: 1.5 }}>
    <Typography component="h3" variant="subtitle1">{relation.organization} · {t(relation.current ? 'organizationSource.inRoster' : 'organizationSource.ended')}</Typography>
    <RecordFields fields={[
      { label: t('organizationSource.validFrom'), value: format(latest.valid_from) },
      { label: t('organizationSource.validUntil'), value: format(latest.valid_until) },
      { label: t('organizationSource.position'), value: positionName ?? t('organizationSource.unassigned') },
    ]} />
    {!readOnly && <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap' }}>
      {relation.current && <Button onClick={() => toggle(positionKey)}>{t('organizationSource.assign')}</Button>}
      <Button onClick={() => toggle(historyKey)}>{t('organizationSource.correct')}</Button>
    </Stack>}
    {editing === positionKey && <AssignmentForm key={relation.position_version} relation={relation}
      assigned={assigned?.position_id} refresh={refresh} onSaved={onSaved} />}
    {editing === historyKey && <HistoryForm key={latest.version} org={relation.organization_id} member={member}
      relation={relation} refresh={refresh} onSaved={onSaved} />}
    <details>
      <Typography component="summary" variant="body2" sx={{ cursor: 'pointer' }}>{t('organizationSource.revisions')}</Typography>
      <Stack spacing={1.25} sx={{ mt: 1 }}>
        {relation.revisions.map((revision) => <RecordFields key={revision.version} fields={[
          { label: t('organizationSource.version'), value: revision.version },
          { label: t('organizationSource.validFrom'), value: format(revision.valid_from) },
          { label: t('organizationSource.validUntil'), value: format(revision.valid_until) },
          { label: t('organizationSource.recordedAt'), value: format(revision.recorded_at) },
          { label: t('organizationSource.source'), value: t(`organizationSource.sources.${revision.source}`) },
          { label: t('organizationSource.actor'), value: revision.actor_id },
          { label: t('fields.note'), value: revision.reason },
        ]} />)}
      </Stack>
    </details>
    {relation.positions.length > 0 && <details open={readOnly || undefined}>
      <Typography component="summary" variant="body2" sx={{ cursor: 'pointer' }}>{t('organizationSource.positionHistory')}</Typography>
      <Stack spacing={1.25} sx={{ mt: 1 }}>
        {relation.positions.map((position) => <RecordFields key={position.id} fields={[
          { label: t('organizationSource.position'), value: position.code + ' · ' + position.assigned_name },
          { label: t('organizationSource.version'), value: position.version },
          { label: t('organizationSource.validFrom'), value: format(position.valid_from) },
          { label: t('organizationSource.validUntil'), value: format(position.valid_until) },
          { label: t('organizationSource.recordedAt'), value: format(position.recorded_at) },
          { label: t('organizationSource.actor'), value: position.actor_id },
          { label: t('fields.note'), value: position.reason },
          { label: t('organizationSource.endReason'), value: position.end_reason },
        ]} />)}
      </Stack>
    </details>}
  </Stack>;
}

function AssignmentForm({ relation, assigned, refresh, onSaved }: {
  relation: RosterRelationship; assigned?: string; refresh: () => void; onSaved: () => void;
}) {
  const { t } = useTranslation('management');
  const query = useResource<PositionCatalog>(catalogPath(relation.organization_id));
  const [value, setValue] = useState(assigned ?? EMPTY_ID);
  return <Resource query={query} loadingShape="fields">{({ entries }) => (
    <MutationForm endpoint={'/management/memberships/' + relation.id + '/position'} lookupReceipt
      action={t('organizationSource.saveAssignment')} disabled={value === (assigned ?? EMPTY_ID)}
      fields={(data) => ({ acting_org_id: relation.organization_id, position_id: value, expected_version: relation.position_version, reason: text(data, 'reason') })}
      onSuccess={onSaved} onConflict={refresh}>
      <Field select label={t('organizationSource.position')} value={value} onChange={(event) => setValue(event.target.value)}>
        {option(EMPTY_ID, t('organizationSource.unassigned'))}
        {entries.filter((entry) => entry.enabled || entry.id === assigned).map((entry) =>
          option(entry.id, entry.code + ' · ' + entry.name))}
      </Field>
      <NoteField />
    </MutationForm>
  )}</Resource>;
}

function HistoryForm({ org, member, relation, refresh, onSaved }: {
  org: string; member: string; relation?: RosterRelationship; refresh: () => void; onSaved: () => void;
}) {
  const { t } = useTranslation('management');
  const { zone } = useAccountTime();
  const [from, setFrom] = useState<LocalTime>({ value: '' });
  const [until, setUntil] = useState<LocalTime>({ value: '' });
  const start = from.value ? resolveLocalTime(from, zone) : relation?.revisions[0].valid_from;
  const end = until.value ? resolveLocalTime(until, zone) : relation?.revisions[0].valid_until;
  const open = relation?.current === true;
  return <MutationForm endpoint="/management/memberships/history" lookupReceipt disabled={!start || (!open && !end)}
    action={t(relation ? 'organizationSource.saveCorrection' : 'organizationSource.backfill')}
    fields={(data) => ({ acting_org_id: org === EMPTY_ID ? text(data, 'organization') : org, account_id: member,
      membership_id: relation?.id ?? EMPTY_ID, expected_version: relation?.revisions[0].version ?? '0',
      valid_from: start, valid_until: open ? null : end, reason: text(data, 'reason') })}
    onSuccess={onSaved} onConflict={refresh}>
    {org === EMPTY_ID && <OrganizationSelect name="organization" required label={t('fields.organization')} path={organizationCandidates('directory_root')} />}
    <DateTimeField name="valid_from" label={t('organizationSource.validFrom')} input={from} onChange={setFrom} required={!relation} />
    {!open && <DateTimeField name="valid_until" label={t('organizationSource.validUntil')} input={until} onChange={setUntil} required={!relation} />}
    <NoteField />
  </MutationForm>;
}
