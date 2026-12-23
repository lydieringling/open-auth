import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Divider from '@mui/material/Divider';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { autonomousCredentialMaxTtl, type Application, type Delivery, type Result, type StreamPolicy } from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import { RecordFields } from '../../components/common/RecordPage';
import OperationResult from '../../components/common/OperationResult';
import StatusChip from '../../components/common/StatusChip';
import Field from '../../components/forms/Field';
import MutationForm, { text } from '../../components/forms/MutationForm';
import { option, NoteField } from '../../components/forms/managementFields';
import Section from '../../components/common/Section';
import type { useResource } from '../../hooks/useResource';
import DateTimeField from '../../components/forms/DateTimeField';
import SerializedDateTimeField from '../../components/forms/SerializedDateTimeField';
import { resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import useNotifications from '../../hooks/useNotifications/useNotifications';
import { PersonnelPolicy, buildPolicy } from './PersonnelPolicy';
import SharingOrganizations, { policySelection, selectionFields, useSharingTree, type SharingTreeQuery } from './SharingOrganizations';

type Action = 'configure' | 'pause' | 'resume' | 'schedule_close' | 'cancel_close' | 'reissue_application' | 'reissue_oidc' | 'close';

const watermarks = ['committed_seq', 'materialized_seq', 'delivered_seq', 'event_acked_seq', 'reconciled_seq'] as const;

export default function ApplicationLifecycle({ application, section, delivery, onReload }: {
  application: Application; section: 'settings' | 'lifecycle' | 'delivery';
  delivery: ReturnType<typeof useResource<Delivery>>; onReload: () => void;
}) {
  const { t } = useTranslation(['management', 'common']);
  const { zone, format } = useAccountTime();
  const notifications = useNotifications();
  const [action, setAction] = useState<Action>('pause');
  const [closeInput, setCloseInput] = useState<LocalTime>({ value: '' });
  const [result, setResult] = useState<Result>();
  const root = '/management/registrations/' + application.id;
  const sharing = application.streams?.membership_history;
  const autonomous = application.session_policy === 'autonomous';
  const tree = useSharingTree(application.base_id, application.id, undefined, section === 'settings' && !autonomous);
  const available: Action[] = [
    application.state === 'paused' ? 'resume' : 'pause',
    delivery.data?.close_at ? 'cancel_close' : 'schedule_close', 'reissue_application', 'reissue_oidc', 'close',
  ];
  const current = section === 'settings' ? 'configure' : available.includes(action) ? action : available[0];
  const closeAt = current === 'schedule_close' ? resolveLocalTime(closeInput, zone) : undefined;

  function finish(result: Result) {
    onReload();
    setCloseInput({ value: '' });
    setResult(result);
  }

  return (
    <Stack spacing={2}>
      {section === 'delivery' ? (
        <Resource query={delivery} loadingShape="fields">{(status) => <>
          <Section title={t('applications.lifecycle.connectionSummary')}>
            <RecordFields fields={[
              { label: t('fields.state'), value: <StatusChip state={status.state} /> },
              { label: t('applications.sessionPolicy.label'), value: t(autonomous ? 'applications.sessionPolicy.autonomous' : 'applications.sessionPolicy.managed') },
              { label: t('applications.lifecycle.credentialDeadline'), value: format(status.credential_expires_at) },
            ]} />
            {status.close_at && <Alert severity="warning">{t('applications.lifecycle.plan', { at: format(status.close_at) })}</Alert>}
            {status.unconfirmed_closure && <Alert severity="warning">{t('applications.lifecycle.closedUnconfirmed')}</Alert>}
            {status.needs_reconcile && <Alert severity="warning">{t('applications.lifecycle.reconcile')}</Alert>}
          </Section>
          {autonomous ? <Alert severity="info">{t('applications.sessionPolicy.delivery')}</Alert> : <>
          <Section title={t('applications.lifecycle.progress')}>
            <Box component="dl" sx={{ m: 0, display: 'grid', gap: 1, gridTemplateColumns: { xs: 'repeat(2, minmax(0, 1fr))', md: 'repeat(5, minmax(0, 1fr))' } }}>
              {watermarks.map((field) => <Box key={field} sx={{ p: 1, minWidth: 0, bgcolor: 'background.paper', borderRadius: 1 }}>
                <Typography component="dt" color="text.secondary" variant="caption">{t(`applications.lifecycle.${field}`)}</Typography>
                <Typography component="dd" variant="h6" sx={{ m: 0, fontVariantNumeric: 'tabular-nums', overflowWrap: 'anywhere' }}>{status[field]}</Typography>
              </Box>)}
            </Box>
            {status.oldest_pending_at && <Typography variant="body2" color="text.secondary">
              {t('applications.lifecycle.oldest', { at: format(status.oldest_pending_at) })}
            </Typography>}
          </Section>
          <Section title={t('applications.lifecycle.instances')}>
            {status.instances.length ? <List dense disablePadding>{status.instances.map((instance) => (
              <ListItem key={instance.instance_name} disableGutters divider sx={{ gap: 1 }}>
                <ListItemText primary={instance.instance_name} secondary={t('applications.lifecycle.lastHeartbeat', {
                  at: format(instance.last_heartbeat),
                })} sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
                <StatusChip state={instance.connected ? 'online' : 'offline'}
                  label={t(instance.connected ? 'applications.lifecycle.online' : 'applications.lifecycle.offline')} />
              </ListItem>
            ))}</List> : <Typography variant="body2" color="text.secondary">{t('workspace.noInstances')}</Typography>}
          </Section>
          </>}
        </>}</Resource>
      ) : <RecordFields fields={[
        { label: t('fields.state'), value: <StatusChip state={delivery.data?.state ?? application.state} /> },
        { label: t('applications.sessionPolicy.label'), value: t(autonomous ? 'applications.sessionPolicy.autonomous' : 'applications.sessionPolicy.managed') },
        { label: t('applications.lifecycle.applicationVersion'), value: application.credential_version },
        { label: t('applications.lifecycle.oidcVersion'), value: application.oidc_secret_version },
      ]} />}
      {section !== 'delivery' && application.state !== 'closed' && delivery.data?.state !== 'closed' && (
        <Section title={t(section === 'settings' ? 'workspace.registrationSettings' : 'applications.lifecycle.operation')}>
          {autonomous && <Alert severity={section === 'settings' ? 'info' : 'warning'}>
            {t(section === 'settings' ? 'applications.sessionPolicy.replacement' : 'applications.sessionPolicy.lifecycle')}
          </Alert>}
          {section === 'lifecycle' && !result && <Field label={t('applications.lifecycle.choose')} select value={current} onChange={(event) => setAction(event.target.value as Action)}>
            {available.map((item) => option(item, t(`applications.lifecycle.actions.${item}`)))}
          </Field>}
          {!result && <MutationForm key={application.version + current} endpoint={root + '/lifecycle'} action={t(`applications.lifecycle.actions.${current}`)}
            disabled={current === 'schedule_close' && !closeAt}
            lookupReceipt onConflict={() => {
              onReload();
              notifications.show(t('common:feedback.staleRecord'), { severity: 'warning', autoHideDuration: 4500 });
            }} onSuccess={finish}
            confirm={current === 'close' ? t(autonomous ? 'applications.sessionPolicy.confirmClose' : 'applications.lifecycle.confirmClose') : undefined}
            fields={(data) => ({
              action: current, expected_version: application.version, reason: text(data, 'reason'),
              ...(current === 'configure' ? {
                name: text(data, 'name'), ttl_seconds: Number(text(data, 'ttl')),
                sync_display_name: data.has('names'), sync_time_zone: data.has('time_zone'),
                ...(application.sync_avatar !== undefined && { sync_avatar: data.has('avatar') }),
                streams: streamSettings(data, autonomous),
                ...(!autonomous && tree.data && { sharing_tree_version: tree.data.revision }),
                launch_uri: text(data, 'launch').trim() || null,
                ...(application.state === 'paused' ? { redirect_uri: text(data, 'redirect') } : {}),
              } : {}),
              ...(closeAt && { close_at: closeAt }),
            })}>
            {current === 'configure' && (
              <>
                <Field label={t('applications.fields.displayName')} name="name" required defaultValue={application.name} />
                <Field label={t('applications.fields.credentialTtl')} name="ttl" type="number" required defaultValue={application.ttl_seconds}
                  helperText={autonomous ? t('applications.sessionPolicy.credentialTtl') : undefined}
                  slotProps={{ htmlInput: { min: 1, max: autonomous ? autonomousCredentialMaxTtl : 4294967295 } }} />
                <Field label={t('applications.fields.redirectUri')} name="redirect" type="url" required={application.state === 'paused'}
                  disabled={application.state !== 'paused'} defaultValue={application.redirect_uri}
                  helperText={application.state !== 'paused' ? t('applications.lifecycle.pauseToEdit') : undefined} />
                <Field label={t('applications.fields.launchUri')} name="launch" type="url" defaultValue={application.launch_uri}
                  helperText={t('applications.fields.launchHint')} slotProps={{ htmlInput: { maxLength: 2048 } }} />
                <Divider />
                <ProfileSharing application={application} />
                {!autonomous && <>
                  <Divider />
                  <MembershipHistorySharing value={sharing} tree={tree} />
                  <Divider />
                  <PersonnelPolicy application={application} value={application.streams?.personnel} tree={tree} />
                </>}
                <Alert severity="info">{t('sharing.changeHint')}</Alert>
              </>
            )}
            {current === 'schedule_close' && <DateTimeField label={t('applications.lifecycle.closeAt')} name="close_at"
              input={closeInput} onChange={setCloseInput} required />}
            <NoteField />
          </MutationForm>}
        </Section>
      )}
      {result && <OperationResult result={result} onClose={() => setResult(undefined)} />}
    </Stack>
  );
}

const profileFields = [
  { key: 'display_name', input: 'names', label: 'syncNames' },
  { key: 'avatar', input: 'avatar', label: 'syncAvatars' },
  { key: 'time_zone', input: 'time_zone', label: 'syncTimeZones' },
] as const;

function ProfileSharing({ application }: { application: Application }) {
  const { t } = useTranslation('management');
  const [read, setRead] = useState<string[]>([
    ...(application.sync_display_name ? ['display_name'] : []),
    ...(application.sync_avatar ? ['avatar'] : []),
    ...(application.sync_time_zone ? ['time_zone'] : []),
  ]);
  const [subscribe, setSubscribe] = useState(application.streams?.platform_profile?.subscribe ?? []);
  const available = profileFields.filter((field) => field.key !== 'avatar' || application.sync_avatar !== undefined);
  return <Stack spacing={1}>
    <Typography component="h3" variant="subtitle1">{t('sharing.profile.title')}</Typography>
    <Typography variant="body2" color="text.secondary">{t('sharing.profile.hint')}</Typography>
    {available.map(({ key, input, label }) => {
      const reading = read.includes(key);
      return <Stack key={key} spacing={0.25} sx={{ borderBottom: 1, borderColor: 'divider', pb: 0.75 }}>
        <FormControlLabel control={<Checkbox name={input} checked={reading} onChange={(event) => {
          const checked = event.target.checked;
          setRead((current) => checked ? [...current, key] : current.filter((field) => field !== key));
          if (!checked) setSubscribe((current) => current.filter((field) => field !== key));
        }} />} label={t(`applications.lifecycle.${label}`)} />
        <FormControlLabel sx={{ ml: 2 }} control={<Checkbox name={'subscribe_' + key} disabled={!reading}
          checked={reading && subscribe.includes(key)} onChange={(event) => setSubscribe((current) =>
            event.target.checked ? [...current, key] : current.filter((field) => field !== key))} />}
          label={t('sharing.subscribeField', { field: t(`sharing.profile.fields.${key}`) })} />
      </Stack>;
    })}
  </Stack>;
}

function MembershipHistorySharing({ value, tree }: { value?: StreamPolicy; tree: SharingTreeQuery }) {
  const { t } = useTranslation('management');
  const [orgs, setOrgs] = useState(() => policySelection(value, true));
  const [historyStart, setHistoryStart] = useState(value?.from);
  const enabled = orgs.ids.length > 0;
  return <Stack spacing={1.5}>
    <Typography component="h3" variant="subtitle1">{t('sharing.historyTitle')}</Typography>
    <SharingOrganizations name="membership_history" label={t('applications.lifecycle.historyOrgs')} query={tree}
      value={orgs} onChange={setOrgs} history borderlessExpand previous={policySelection(value, true)} />
    {enabled && <>
      <SerializedDateTimeField name="history_from" label={t('sharing.historyFrom')} initial={value?.from} required onResolved={setHistoryStart} />
      <SerializedDateTimeField name="history_until" label={t('sharing.historyUntil')} initial={value?.until} after={historyStart} />
      <FormControlLabel control={<Checkbox name="history_events" defaultChecked={Boolean(value?.subscribe?.length)} />}
        label={t('applications.lifecycle.historyEvents')} />
    </>}
  </Stack>;
}

function streamSettings(data: FormData, autonomous: boolean) {
  const read = [data.has('names') && 'display_name', data.has('avatar') && 'avatar', data.has('time_zone') && 'time_zone'].filter(Boolean);
  const history = selectionFields(data, 'membership_history', true);
  return {
    platform_profile: read.length ? { read, subscribe: read.filter(k => data.has('subscribe_' + k)) } : {},
    ...(!autonomous && {
      membership_history: history.history_org_ids?.length || history.history_org_root_ids?.length ? {
        read: ['membership'], subscribe: data.has('history_events') ? ['membership'] : [],
        ...history, from: text(data, 'history_from').trim(), until: text(data, 'history_until').trim() || undefined,
      } : {},
      ...(data.has('hr_change') && { personnel: buildPolicy(data) }),
    }),
  };
}
