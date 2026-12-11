import { useAccountTime } from '../../time/useAccountTime';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Stack from '@mui/material/Stack';
import KeyOutlined from '@mui/icons-material/KeyOutlined';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { scoped, type PendingActivation } from '../../api/management';
import CursorControls from '../../components/common/CursorControls';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import { userColumn, UserName } from '../../components/common/UserAvatar';
import { recordPath } from '../../components/common/RecordPage';
import RecordsGrid, { recordActions } from '../../components/common/RecordsGrid';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useWorkbenchSummary } from '../../hooks/useWorkbenchSummary';
import { useWorkspace } from '../../router/workspaceContext';

export function ApprovalQueues({ accounts = false }: { accounts?: boolean }) {
  const { t } = useTranslation('management');
  const { root, kind, actingOrgId } = useWorkspace();
  const counts = useWorkbenchSummary(kind, actingOrgId).data?.counts;
  const approvals = counts?.approvals_actionable;
  const activations = counts?.activations_actionable;
  return <Tabs value={accounts ? 'accounts' : 'requests'} variant="scrollable" aria-label={t('approvals.queueLabel')}>
    <Tab component={Link} to={root + '/approvals'} value="requests"
      label={approvals === undefined ? t('approvals.requests') : t('approvals.countedTab', { name: t('approvals.requests'), count: approvals })} />
    <Tab component={Link} to={root + '/approvals/accounts'} value="accounts"
      label={activations === undefined ? t('approvals.accounts') : t('approvals.countedTab', { name: t('approvals.accounts'), count: activations })} />
  </Tabs>;
}

const states = ['needs_action', 'mail_pending', 'awaiting_recipient'] as const;
type ActivationState = typeof states[number];
const isActivationState = (value: string): value is ActivationState => states.some((state) => state === value);

export default function ActivationQueue() {
  const { format } = useAccountTime();
  const { t } = useTranslation(['management', 'navigation', 'common']);
  const workspace = useWorkspace();
  const system = workspace.kind === 'system';
  const [params, setParams] = useSearchParams();
  const rawState = params.get('state') ?? '';
  const state = isActivationState(rawState) ? rawState : '';
  const compact = useMediaQuery((theme) => theme.breakpoints.down('sm'));
  const setState = (value: string) => setParams(value ? { state: value } : {}, { replace: true });
  const navigate = useNavigate();
  const queue = useCursorPage<PendingActivation>(scoped('accounts/activations', workspace.actingOrgId, { state }));
  const summary = useWorkbenchSummary(workspace.kind, workspace.actingOrgId);
  const rows = queue.data?.data ?? [];
  const detailRoot = workspace.root + (system ? '/accounts' : '/members');
  const detailPath = (row: PendingActivation) => recordPath(detailRoot + '/' + row.id, { action: 'activate' });
  const title = t('navigation:pages.approvals');
  return <PageContainer title={title} breadcrumbs={[{ title, path: workspace.root + '/approvals' }, { title: t('approvals.accounts') }]}
    onRefresh={() => { queue.reload(); summary.reload(); }}>
    <Stack spacing={2}>
      <ApprovalQueues accounts />
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
        <Field select label={t('approvals.activationState')} value={state} onChange={(event) => setState(event.target.value)}
          sx={{ maxWidth: '20rem' }} slotProps={{ select: { displayEmpty: true } }}>
          {option('', t('filters.all'))}{states.map((value) => option(value, t(`approvals.${value}`)))}
        </Field>
        {state && <Button onClick={() => setState('')} sx={{ alignSelf: 'flex-start' }}>{t('approvals.resetFilters')}</Button>}
      </Stack>
      {!queue.loading && !queue.error && <Typography role="status" variant="body2" color="text.secondary">
        {t('approvals.pageCount', { count: rows.length })}
      </Typography>}
      {!queue.loading && !queue.error && !rows.length && <Alert severity="info">{t('approvals.emptyActivations')}</Alert>}
      {compact ? <Resource query={queue}>{() => (
        <Stack component="ul" spacing={1.5} sx={{ m: 0, p: 0, listStyle: 'none' }}>
          {rows.map((row) => <Card component="li" variant="outlined" key={row.id}>
            <CardContent>
              <Stack spacing={1} sx={{ overflowWrap: 'anywhere' }}>
                <Typography component="h2" variant="subtitle1"><UserName user={row} /></Typography>
                <Typography variant="body2" color="text.secondary">{row.login_name}</Typography>
                <Typography variant="body2">{isActivationState(row.activation_state) ? t(`approvals.${row.activation_state}`) : row.activation_state}</Typography>
                {row.action_expires_at && <Typography variant="body2" color="text.secondary">{t('approvals.expiresAt', { at: format(row.action_expires_at) })}</Typography>}
                <Button component={Link} to={detailPath(row)} sx={{ alignSelf: 'flex-start' }}>
                  {t(row.channel ? 'approvals.resendActivation' : 'organizations.dialog.activate')}
                </Button>
              </Stack>
            </CardContent>
          </Card>)}
        </Stack>
      )}</Resource> : (rows.length > 0 || queue.loading || queue.error !== undefined) &&
        <RecordsGrid rows={rows} loading={queue.loading} error={queue.error} onRefresh={queue.reload}
        rowPath={detailPath}
        hideFooter paginationModel={{ page: 0, pageSize: 50 }} columns={[
          userColumn<PendingActivation>(t(system ? 'organizations.columns.user' : 'organizations.columns.member')),
          { field: 'login_name', headerName: t('common:fields.loginName'), minWidth: 145 },
          { field: 'activation_state', headerName: t('approvals.activationState'), minWidth: 140,
            valueFormatter: (value: typeof states[number]) => t(`approvals.${value}`) },
          { field: 'channel', headerName: t('approvals.activationChannel'), minWidth: 130, valueFormatter: (value?: string) =>
            value ? t(value === 'email' ? 'organizations.credential.sendEmail' : 'organizations.credential.inPerson') : '—' },
          { field: 'mail_state', headerName: t('approvals.mailState'), minWidth: 120,
            valueFormatter: (value: PendingActivation['mail_state']) => value ? t(`approvals.mailStates.${value}`) : '—' },
          { field: 'action_expires_at', headerName: t('approvals.actionDeadline'), minWidth: 216, valueFormatter: format },
          recordActions<PendingActivation>(t('fields.actions'), (row) => [{ id: 'activate', icon: <KeyOutlined />,
            label: t(row.channel ? 'approvals.resendActivation' : 'organizations.dialog.activate'), onClick: () => void navigate(detailPath(row)) }]),
        ]} />}
      <CursorControls {...queue} />
    </Stack>
  </PageContainer>;
}
