import { useLayoutEffect, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import Button from '@mui/material/Button';
import { post } from '../../api/client';
import CopyValue from '../../components/common/CopyValue';
import { Failure } from '../../components/common/Feedback';
import type { Application, StreamPolicy } from '../../api/management';
import Field from '../../components/forms/Field';
import SerializedDateTimeField from '../../components/forms/SerializedDateTimeField';
import { useAccountTime } from '../../time/useAccountTime';
import SharingOrganizations, { policySelection, selectionFields, type SharingTreeQuery } from './SharingOrganizations';

const fields = ['staff_number', 'personnel_type', 'employment_start', 'employment_until', 'employment_status',
  'position', 'probation_period', 'contract_period'] as const;
const requiredForHistory = ['employment_start', 'employment_until'];

export function buildPolicy(data: FormData): Partial<StreamPolicy> & { confirmation_id?: string } {
  const field = (key: string) => String(data.get('hr_' + key) ?? '').trim();
  const read = fields.filter((key) => data.has('read_' + key));
  if (!read.length) return {};
  return {
    read,
    subscribe: read.filter((key) => data.has('sub_' + key)),
    ...selectionFields(data, 'hr_current'),
    ...selectionFields(data, 'hr_history', true),
    from: field('from') || undefined,
    until: field('until') || undefined,
    expires_at: field('expires_at'),
    purpose: field('purpose'),
    confirmation_id: field('confirmation_id') || undefined,
  };
}

export function PersonnelPolicy({ value, approval = false, application, tree, onChange }: {
  value?: StreamPolicy; approval?: boolean; application?: Application; tree: SharingTreeQuery; onChange?: () => void;
}) {
  const { t } = useTranslation('management');
  const { t: hr } = useTranslation('personnel');
  const [draft, setDraft] = useState('');
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const generation = useRef(0);
  function clearDraft() {
    generation.current++;
    setDraft('');
    setError(undefined);
    onChange?.();
  }

  async function prepare(form: HTMLFormElement) {
    if (!application || busy || !tree.data) return;
    for (const control of form.querySelectorAll<HTMLInputElement>('input[name^="hr_"][name$="_confirm_dynamic_scope"]')) {
      if (!control.reportValidity()) return;
    }
    const policy = { ...buildPolicy(new FormData(form)), confirmation_id: undefined };
    const current = ++generation.current;
    setBusy(true);
    setDraft('');
    setError(undefined);
    try {
      const result = await post<{ draft: string }>('/personnel/sharing-draft', {
        base_id: application.base_id, registration_id: application.id, expected_version: application.version,
        tree_version: tree.data.revision, policy,
      });
      if (current === generation.current) setDraft(result.draft);
    } catch (failure) {
      if (current === generation.current) setError(failure);
    } finally {
      setBusy(false);
    }
  }

  const { format } = useAccountTime();
  const [open, setOpen] = useState(approval);
  const [read, setRead] = useState(value?.read ?? []);
  const [subscribe, setSubscribe] = useState(value?.subscribe ?? []);
  const [orgs, setOrgs] = useState(() => policySelection(value));
  const [history, setHistory] = useState(() => policySelection(value, true));
  const [historyStart, setHistoryStart] = useState(value?.from);
  const hasHistory = history.ids.length > 0;
  const missingHistory = (items: string[]) => hasHistory && items.includes('employment_status') && requiredForHistory.some((key) => !items.includes(key));
  const readError = missingHistory(read);
  const subscribeError = missingHistory(subscribe);
  const readStatus = useRef<HTMLInputElement>(null);
  const subscribeStatus = useRef<HTMLInputElement>(null);
  const historyMessage = t('sharing.personnel.historyFields');
  useLayoutEffect(() => {
    readStatus.current?.setCustomValidity(readError ? historyMessage : '');
    subscribeStatus.current?.setCustomValidity(subscribeError ? historyMessage : '');
  }, [open, readError, subscribeError, historyMessage]);

  function toggleRead(key: string, checked: boolean) {
    setRead((current) => checked ? [...current, key] : current.filter((item) => item !== key));
    if (!checked) setSubscribe((current) => current.filter((item) => item !== key));
  }

  return <Stack spacing={1.5} sx={{ minWidth: 0 }} onChange={clearDraft}>
    {!approval && <>
      <Typography component="h3" variant="subtitle1">{t('sharing.personnel.title')}</Typography>
      <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
        {value?.read?.length ? t('sharing.personnel.current', {
          fields: fields.filter((key) => value.read.includes(key)).map((key) => t(`sharing.personnel.fields.${key}`)).join(' · '),
          expiry: format(value.expires_at),
        }) : t('sharing.personnel.disabled')}
      </Typography>
      {!open && value?.read?.length ? <>
        <SharingOrganizations query={tree} label={t('sharing.personnel.currentOrgs')} value={policySelection(value)} intersectDirectory />
        <SharingOrganizations query={tree} label={t('sharing.personnel.historyOrgs')} value={policySelection(value, true)} history intersectDirectory />
      </> : null}
      <FormControlLabel control={<Checkbox name="hr_change" checked={open} onChange={(event) => setOpen(event.target.checked)} />}
        label={t('sharing.personnel.edit')} />
    </>}
    {open && <>
      <Alert severity="info">{t(approval ? 'sharing.personnel.confirmHint' : 'sharing.personnel.hint')}</Alert>
      <Box component="fieldset" sx={{ m: 0, p: 1.5, minWidth: 0, border: 1, borderColor: 'divider', borderRadius: 1 }}>
        <Typography component="legend" variant="subtitle2" sx={{ px: 0.5 }}>{t('sharing.personnel.fieldSelection')}</Typography>
        {fields.map((key, index) => {
          const label = t(`sharing.personnel.fields.${key}`);
          const reading = read.includes(key);
          return <Box key={key} sx={{ display: 'grid', alignItems: 'center', gap: 0.5,
            gridTemplateColumns: { xs: 'minmax(0, 1fr)', sm: 'minmax(8rem, 1fr) minmax(0, 1fr)' },
            borderBottom: index === fields.length - 1 ? 0 : 1, borderColor: 'divider', py: 0.5 }}>
            <Typography variant="body2">{label}</Typography>
            <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center' }}>
              <FormControlLabel control={<Checkbox name={'read_' + key} checked={reading}
                required={approval && index === 0 && !read.length}
                slotProps={{ input: { ref: key === 'employment_status' ? readStatus : undefined, 'aria-label': t('sharing.readField', { field: label }) } }}
                onChange={(event) => toggleRead(key, event.target.checked)} />} label={t('sharing.read')} />
              <FormControlLabel control={<Checkbox name={'sub_' + key} checked={reading && subscribe.includes(key)} disabled={!reading}
                slotProps={{ input: { ref: key === 'employment_status' ? subscribeStatus : undefined, 'aria-label': t('sharing.subscribeField', { field: label }) } }}
                onChange={(event) => setSubscribe((current) => event.target.checked ? [...current, key] : current.filter((item) => item !== key))} />}
                label={t('sharing.subscribe')} />
            </Stack>
          </Box>;
        })}
      </Box>
      {(readError || subscribeError) && <Alert severity="warning">{historyMessage}</Alert>}
      {!read.length ? <Alert severity={approval ? 'info' : 'warning'}>{t(approval ? 'sharing.personnel.chooseFields' : 'sharing.personnel.revoke')}</Alert>
        : <>
          <Field name="hr_purpose" label={t('sharing.personnel.purpose')} defaultValue={value?.purpose} multiline required />
          <SharingOrganizations name="hr_current" label={t('sharing.personnel.currentOrgs')} query={tree} value={orgs}
            intersectDirectory previous={approval ? undefined : policySelection(value)}
            onChange={next => { setOrgs(next); clearDraft(); }} />
          <SharingOrganizations name="hr_history" label={t('sharing.personnel.historyOrgs')} query={tree} value={history}
            history intersectDirectory previous={approval ? undefined : policySelection(value, true)}
            onChange={next => { setHistory(next); clearDraft(); }}
            copy={orgs.ids.length ? () => { setHistory({ ...orgs, ids: [...orgs.ids] }); clearDraft(); } : undefined} />
          {hasHistory && <>
            <SerializedDateTimeField name="hr_from" label={t('sharing.historyFrom')} initial={value?.from} required onResolved={setHistoryStart} />
            <SerializedDateTimeField name="hr_until" label={t('sharing.historyUntil')} initial={value?.until} after={historyStart} />
          </>}
          <SerializedDateTimeField name="hr_expires_at" label={t('sharing.personnel.expires')} initial={value?.expires_at} required future />
          {application && <>
            <Button type="button" variant="outlined" disabled={busy || readError || subscribeError || !tree.data || !(orgs.ids.length || hasHistory)}
              onClick={event => { if (event.currentTarget.form) void prepare(event.currentTarget.form); }}>{hr('lookup.prepare')}</Button>
            {Boolean(error) && <Failure error={error} />}
            {draft && <Stack spacing={1}>
              <Alert severity="info">{hr('lookup.send')}</Alert>
              <Stack sx={{ maxHeight: '10rem', overflow: 'auto' }}>
                <CopyValue value={draft} label={hr('operation.copy')} caption={hr('lookup.code')} />
              </Stack>
            </Stack>}
          </>}
          {!approval && <Field name="hr_confirmation_id" label={t('sharing.personnel.confirmation')} helperText={t('sharing.personnel.confirmationHint')} />}
        </>}
      </>}
  </Stack>;
}
