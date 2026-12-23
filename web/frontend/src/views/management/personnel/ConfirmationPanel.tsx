import { useState, type FormEvent } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import type { StreamPolicy } from '../../../api/management';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import CopyValue from '../../../components/common/CopyValue';
import Section from '../../../components/common/Section';
import Field from '../../../components/forms/Field';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import { isRecordId } from '../../../router/workspaceContext';
import { compareInstants } from '../../../time/calendar';
import { PersonnelPolicy, buildPolicy } from '../PersonnelPolicy';
import SharingOrganizations, { policySelection, useSharingTree } from '../SharingOrganizations';
import { PersonnelInputError, usePersonnelPage, usePersonnelQuery, useScopeError } from './api';
import { DefinitionRows, Instant } from './Presentation';
import { formText, usePersonnelLabel } from './model';
import type { PersonnelPanelProps } from './panel';
import PersonnelSearchForm from './SearchForm';

interface Choice { id: string; name: string; version?: string }
interface Detail {
  registration_id: string; name: string; expected_version: string; policy: StreamPolicy;
  scope_version: string; current: string[]; history: string[];
}

export default function ConfirmationPanel(props: PersonnelPanelProps) {
  const { scope, actions, setDirty, refresh, onPermissionLost } = props;
  const [draft, setDraft] = useState('');
  const [selected, setSelected] = useState<Choice>();
  const detail = usePersonnelQuery<Detail>(scope, 'sharing_detail', { draft }, Boolean(draft), refresh);
  const registrationId = draft ? detail.data?.registration_id : selected?.id;
  const tree = useSharingTree(scope.base_id, registrationId, scope, Boolean(registrationId && isRecordId(registrationId)));
  useScopeError(detail.error, onPermissionLost);
  useScopeError(tree.error, onPermissionLost);
  const label = usePersonnelLabel();
  const { t: management } = useTranslation('management');
  const { t } = useTranslation('personnel');
  const dialogs = useDialogs();
  const [confirmation, setConfirmation] = useState('');
  const [formVersion, setFormVersion] = useState(0);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    if (draft && (!detail.data || detail.loading || detail.error)) return;
    const registration = detail.data?.registration_id ?? formText(data, 'registration');
    const version = detail.data?.expected_version ?? formText(data, 'version');
    const policy = detail.data?.policy ?? buildPolicy(data);
    const hasHistory = Boolean(policy.history_org_ids?.length || policy.history_org_root_ids?.length);
    const hasCurrent = Boolean(policy.org_ids?.length || policy.org_root_ids?.length);
    const dynamic = Boolean(policy.org_root_ids?.length || policy.history_org_root_ids?.length);
    if (!isRecordId(registration) || !/^[1-9][0-9]*$/.test(version) || !policy.read?.length
      || !tree.data || !policy.purpose || !policy.expires_at || !(hasCurrent || hasHistory)
      || hasHistory && !policy.from || policy.from && policy.until && compareInstants(policy.from, policy.until) >= 0
      || Date.parse(policy.expires_at) <= Date.now()) {
      await actions.run(async () => { throw new PersonnelInputError('confirmation.missingPolicy'); });
      return;
    }
    if (!await dialogs.confirm(t(dynamic ? 'confirmation.confirmSubtree' : 'confirmation.confirm'),
      { title: t('confirmation.action'), okText: t('confirmation.action') })) return;
    await actions.run(async () => {
      const result = await actions.change('confirm', {
        ...scope, registration_id: registration, expected_version: version, policy,
        ...(detail.data ? { scope_version: detail.data.scope_version } : { tree_version: tree.data?.revision }),
      }, false);
      setConfirmation(result.id);
      setDraft('');
      setSelected(undefined);
      setFormVersion(value => value + 1);
      setDirty(false);
    });
  }

  return <Section title={t('confirmation.details')}>
    <Typography variant="body2" color="text.secondary">{t('confirmation.description')}</Typography>
    {confirmation && <Alert severity="success">
      {t('confirmation.id')}
      <CopyValue value={confirmation} label={t('confirmation.copy')} />
    </Alert>}
    <Stack key={formVersion} spacing={2}>
      <Stack component="form" spacing={1} onSubmit={event => {
        event.preventDefault();
        setConfirmation('');
        setDraft(formText(new FormData(event.currentTarget), 'draft'));
      }}>
        <Field name="draft" label={t('lookup.code')} required multiline maxRows={4}
          onChange={() => { setDraft(''); setConfirmation(''); setDirty(true); }} />
        <Button type="submit" variant="outlined" sx={{ alignSelf: 'flex-start' }}>{t('lookup.inspect')}</Button>
      </Stack>
      {draft && <Resource query={detail}>{row => <Stack component="form" spacing={2} onSubmit={event => void submit(event)}>
        <DefinitionRows rows={[
          { label: t('confirmation.registration'), value: row.name + ' · ' + row.registration_id },
          { label: t('confirmation.version'), value: row.expected_version },
          { label: management('sharing.personnel.purpose'), value: row.policy.purpose },
          { label: management('sharing.read'), value: row.policy.read.map(label).join(' · ') },
          { label: management('sharing.subscribe'), value: row.policy.subscribe.map(label).join(' · ') || label('none') },
          { label: management('sharing.historyFrom'), value: row.policy.from ? <Instant value={row.policy.from} /> : label('none') },
          { label: management('sharing.historyUntil'), value: row.policy.until ? <Instant value={row.policy.until} /> : label('none') },
          { label: management('sharing.personnel.expires'), value: <Instant value={row.policy.expires_at} /> },
        ]} />
        <SharingOrganizations query={tree} label={management('sharing.personnel.currentOrgs')}
          value={policySelection(row.policy)} reviewed={row.current} intersectDirectory />
        <SharingOrganizations query={tree} label={management('sharing.personnel.historyOrgs')}
          value={policySelection(row.policy, true)} reviewed={row.history} history intersectDirectory />
        <Button type="submit" variant="contained" disabled={detail.loading || !tree.data}>{t('confirmation.action')}</Button>
      </Stack>}</Resource>}
      <Choices {...props} view="sharing_orgs" />
      <Stack spacing={2} sx={{ display: draft ? 'none' : 'flex' }}>
        <Choices {...props} view="registrations" select={row => { setSelected(row); setDirty(true); setConfirmation(''); }} />
        <Stack component="form" spacing={2} sx={{ maxWidth: '48rem' }}
          onSubmit={event => void submit(event)} onChange={() => { setDirty(true); setConfirmation(''); }}>
          {selected?.name && <Typography>{selected.name}</Typography>}
          <Field name="registration" label={t('confirmation.registration')} required helperText={t('confirmation.helper')}
            value={selected?.id ?? ''} onChange={event => setSelected({ id: event.target.value, name: '' })} />
          <Field name="version" label={t('confirmation.version')} required value={selected?.version ?? ''}
            onChange={event => setSelected({ id: selected?.id ?? '', name: '', version: event.target.value })}
            slotProps={{ htmlInput: { inputMode: 'numeric', pattern: '[1-9][0-9]*', maxLength: 20 } }} />
          {registrationId && isRecordId(registrationId) && <PersonnelPolicy approval tree={tree}
            onChange={() => { setDirty(true); setConfirmation(''); }} />}
          <Button variant="contained" type="submit" disabled={!tree.data} sx={{ alignSelf: 'flex-start' }}>{t('confirmation.action')}</Button>
        </Stack>
      </Stack>
    </Stack>
  </Section>;
}

function Choices({ scope, refresh, onPermissionLost, view, select }: PersonnelPanelProps & {
  view: 'registrations' | 'sharing_orgs'; select?: (row: Choice) => void;
}) {
  const { t } = useTranslation('personnel');
  const [search, setSearch] = useState<{ text: string; revision: number }>();
  const query = usePersonnelPage<Choice>(scope, view, { search: search?.text }, search !== undefined, refresh, search?.revision);
  useScopeError(query.error, onPermissionLost);
  return <Stack spacing={1} ref={query.listStart}>
    <PersonnelSearchForm label={t(view === 'registrations' ? 'lookup.registration' : 'lookup.organization')}
      loading={query.loading} submit={text => setSearch(current => ({ text, revision: (current?.revision ?? 0) + 1 }))} />
    {search !== undefined && <>
      <Resource query={query}>{({ data }) => data.length ? data.map(row => <Stack key={row.id} spacing={0.5}>
        <Typography variant="subtitle2">{row.name}{row.version && ' · v' + row.version}</Typography>
        <CopyValue value={row.id} label={t('operation.copy')} />
        {select && <Button sx={{ alignSelf: 'flex-start' }} onClick={() => { select(row); setSearch(undefined); }}>
          {t('lookup.select')}
        </Button>}
      </Stack>) : <Alert severity="info">{t('lookup.empty')}</Alert>}</Resource>
      <CursorControls {...query} />
    </>}
  </Stack>;
}
