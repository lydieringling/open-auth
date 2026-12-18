import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { autonomousCredentialMaxTtl, type Application, type Delivery, type Result } from '../../api/management';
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
import { resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import useNotifications from '../../hooks/useNotifications/useNotifications';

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
  const sharing = application.member_sharing;
  const autonomous = application.session_policy === 'autonomous';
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
                ...(application.sync_employee_number !== undefined && { sync_employee_number: data.has('employee_number') }),
                ...(application.sync_avatar !== undefined && { sync_avatar: data.has('avatar') }),
                member_sharing: {
                  profile_events: data.has('profile_events'),
                  ...(!autonomous && {
                    history_events: data.has('history_events'),
                    history_org_ids: text(data, 'history_org_ids').split(/[\s,，]+/).filter(Boolean),
                    history_from: text(data, 'history_from').trim() || undefined,
                    history_until: text(data, 'history_until').trim() || undefined,
                  }),
                },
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
                <FormControlLabel control={<Checkbox name="names" defaultChecked={application.sync_display_name} />}
                  label={t('applications.lifecycle.syncNames')} />
                {application.sync_avatar !== undefined && <FormControlLabel control={<Checkbox name="avatar" defaultChecked={application.sync_avatar} />}
                  label={t('applications.lifecycle.syncAvatars')} />}
                {application.sync_employee_number !== undefined && <FormControlLabel control={<Checkbox name="employee_number" defaultChecked={application.sync_employee_number} />}
                  label={t('applications.lifecycle.syncEmployee')} />}
                <FormControlLabel control={<Checkbox name="time_zone"  defaultChecked={application.sync_time_zone} />}
                  label={t('applications.lifecycle.syncTimeZones')} />
                <FormControlLabel control={<Checkbox name="profile_events" defaultChecked={sharing?.profile_events ?? false} />}
                  label={t('applications.lifecycle.profileEvents')} />
                {!autonomous && <>
                  <Field name="history_org_ids" multiline label={t('applications.lifecycle.historyOrgs')}
                    helperText={t('applications.lifecycle.historyHint')} defaultValue={sharing?.history_org_ids.join(', ') ?? ''} />
                  <Field name="history_from" label={t('applications.lifecycle.historyFrom')}
                    placeholder="2026-01-01T00:00:00+08:00" defaultValue={sharing?.history_from ?? ''} />
                  <Field name="history_until" label={t('applications.lifecycle.historyUntil')}
                    placeholder="2027-01-01T00:00:00+08:00" defaultValue={sharing?.history_until ?? ''} />
                  <FormControlLabel control={<Checkbox name="history_events" defaultChecked={sharing?.history_events ?? false} />}
                    label={t('applications.lifecycle.historyEvents')} />
                </>}
                <Alert severity="info">{t('applications.lifecycle.sharingHint')}</Alert>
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
