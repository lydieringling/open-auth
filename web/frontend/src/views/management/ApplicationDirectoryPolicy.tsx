import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Checkbox from '@mui/material/Checkbox';
import Chip from '@mui/material/Chip';
import FormControlLabel from '@mui/material/FormControlLabel';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { mappingModes, type Application, type ApplicationDirectoryPolicy, type MappingMode } from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import Field from '../../components/forms/Field';
import { NoteField, option } from '../../components/forms/managementFields';
import MutationForm, { text } from '../../components/forms/MutationForm';
import OrganizationSelect, { organizationCandidates, organizationLabel } from '../../components/forms/OrganizationSelect';
import type { useResource } from '../../hooks/useResource';
import { useAccountTime } from '../../time/useAccountTime';

export default function DirectoryPolicyPanel({ application, query, onSaved }: {
  application: Application; query: ReturnType<typeof useResource<ApplicationDirectoryPolicy>>; onSaved: () => void;
}) {
  const path = '/management/registrations/' + application.id + '/directory';
  return <Resource query={query} loadingShape="fields">{(policy) => <PolicyForm key={policy.scope_version}
    path={path} app={application} policy={policy} refresh={onSaved} />}</Resource>;
}

function PolicyForm({ path, app, policy, refresh }: { path: string; app: Application; policy: ApplicationDirectoryPolicy; refresh: () => void }) {
  const { t } = useTranslation('management');
  const { format } = useAccountTime();
  const [mode, setMode] = useState<MappingMode | ''>(policy.mapping_mode === 'legacy' ? '' : policy.mapping_mode);
  const [permission, setPermission] = useState(policy.permission);
  const [roots, setRoots] = useState(policy.root_ids.map((id) => ({ id, label: id === app.base_id ? app.base_name : id })));
  const [duties, setDuties] = useState(policy.include_duties);
  const [local, setLocal] = useState(policy.local_accounts);
  const [positions, setPositions] = useState(policy.include_positions);
  const [hireDate, setHireDate] = useState(policy.include_hire_date);
  const [revision, setRevision] = useState(0);
  const enabled = permission !== 'none';
  const awaitingReview = mode === 'complete' && policy.mapping_mode === 'partial' && !policy.mapping_ready;
  if (app.session_policy === 'autonomous') {
    return <Section title={t('applications.directory.title')}>
      <RecordFields fields={[
        { label: t('applications.directory.mode'), value: t('applications.directory.partial') },
        { label: t('applications.directory.permission'), value: t('applications.directory.none') },
        { label: t('applications.directory.local'), value: t('applications.directory.all') },
      ]} />
      <Alert severity="info">{t('applications.sessionPolicy.scope')}</Alert>
    </Section>;
  }
  return <Stack spacing={2}>
    <Section title={t('applications.directory.progress')}>
      <RecordFields fields={[
        { label: t('applications.directory.mode'), value: t(`applications.directory.${policy.mapping_mode}`) },
        { label: t('applications.directory.permission'), value: t(`applications.directory.${policy.permission}`) },
        { label: t('applications.directory.scopeVersion'), value: policy.scope_version },
        { label: t('applications.directory.epoch'), value: policy.epoch },
        { label: t('applications.directory.ready'), value: t(policy.ready ? 'applications.directory.active' : 'applications.directory.inactive') },
        { label: t('applications.directory.snapshot'), value: policy.snapshot_watermark },
        { label: t('applications.directory.sourcePending'), value: policy.source_pending },
        { label: t('applications.directory.acked'), value: policy.acked_seq + ' / ' + policy.delivered_seq },
        { label: t('applications.directory.lag'), value: String(policy.lag_seconds) },
        { label: t('applications.directory.lastAck'), value: format(policy.last_ack_at) },
      ]} />
    </Section>
    {app.state !== 'closed' && <Section title={t('applications.directory.title')}>
      <MutationForm endpoint={path} action={t('applications.directory.save')} lookupReceipt disabled={!mode || awaitingReview} onSuccess={refresh} onConflict={refresh}
        fields={(data) => ({ mapping_mode: mode, permission, local_accounts: local,
          root_ids: enabled ? roots.map((root) => root.id) : [], include_duties: permission === 'mirror' && duties, include_positions: enabled && positions,
          include_hire_date: enabled && hireDate, expected_version: app.version, reason: text(data, 'reason') })}>
        <Field select required label={t('applications.directory.mode')} value={mode} slotProps={{ select: { displayEmpty: true } }}
          onChange={(event) => {
            const value = event.target.value as MappingMode | '';
            setMode(value);
            if (value !== 'partial' && local === 'unmapped') setLocal('maintenance');
          }}>
          <MenuItem value="" disabled>{t('applications.directory.selectMode')}</MenuItem>
          {mappingModes.map((value) => option(value, t(`applications.directory.${value}`)))}
        </Field>
        {awaitingReview && <Alert severity="info">{t('applications.directory.reviewRequired')}</Alert>}
        <Field select label={t('applications.directory.permission')} value={permission}
          onChange={(event) => setPermission(event.target.value as typeof permission)}>
          {(['none', 'mirror', 'lookup'] as const).map((value) => option(value, t(`applications.directory.${value}`)))}
        </Field>
        <Field select label={t('applications.directory.local')} value={local} onChange={(event) => setLocal(event.target.value as typeof local)}>
          {(['disabled', 'maintenance', 'unmapped'] as const).filter((value) => value !== 'unmapped' || mode === 'partial')
            .map((value) => option(value, t(`applications.directory.${value}`)))}
        </Field>
        {enabled && <>
          {permission === 'mirror' && <FormControlLabel control={<Checkbox checked={duties} onChange={(event) => setDuties(event.target.checked)} />}
            label={t('applications.directory.duties')} />}
          <FormControlLabel control={<Checkbox checked={positions} onChange={(event) => setPositions(event.target.checked)} />}
            label={t('applications.directory.positions')} />
          <FormControlLabel control={<Checkbox checked={hireDate} onChange={(event) => setHireDate(event.target.checked)} />}
            label={t('hireDate.directoryPermission')} />
          {roots.length > 0 ? <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
            {roots.map((root) => <Chip key={root.id} label={root.label} onDelete={() => setRoots((items) => items.filter(({ id }) => id !== root.id))}
              sx={{ maxWidth: '100%' }} />)}
          </Stack> : <Typography color="text.secondary">{t('applications.directory.defaultRoot', { base: app.base_name })}</Typography>}
          {roots.length < 64 && <OrganizationSelect key={revision} label={t('applications.directory.addRoot')} path={organizationCandidates('directory_root')}
            onSelect={(item) => {
              if (!item) return;
              setRoots((items) => items.some(({ id }) => id === item.id) ? items : [...items, {
                id: item.id, label: organizationLabel(item.name, item.ancestor_path, item.ambiguous ? item.id : undefined),
              }]);
              setRevision((value) => value + 1);
            }} />}
        </>}
        <NoteField />
      </MutationForm>
    </Section>}
  </Stack>;
}
