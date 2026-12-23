import { useMemo, useState } from 'react';
import ReceiptLongOutlined from '@mui/icons-material/ReceiptLongOutlined';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import type { Theme } from '@mui/material/styles';
import type { GridColDef } from '@mui/x-data-grid';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { ApiError } from '../../api/client';
import { scoped, type AuditEntry, type Result } from '../../api/management';
import { memberAuditPath } from '../../api/messages';
import { Failure, Resource } from '../../components/common/Feedback';
import CursorControls from '../../components/common/CursorControls';
import PageContainer from '../../components/common/PageContainer';
import RecordPage, { RecordFields, RecordMissing, recordPath } from '../../components/common/RecordPage';
import RecordsGrid, { recordActions } from '../../components/common/RecordsGrid';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import MutationForm from '../../components/forms/MutationForm';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useResource } from '../../hooks/useResource';
import { useCSVDownload } from '../../hooks/useCSVDownload';
import { useTextFilter } from '../../hooks/useTextFilter';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useActivityActionLabel } from '../../i18n/useMessageLabel';
import { useWorkspace } from '../../router/workspaceContext';
import DateTimeField from '../../components/forms/DateTimeField';
import { compareInstants, localTimeFor, resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import MemberAudit from './MemberAudit';

const empty: AuditEntry[] = [];
const day = 86_400_000;

function operationPath(listPath: string, id: string, task?: string) {
  return recordPath(listPath, { operation: id, ...(task && { task }) });
}

export default function Audit() {
  const { t } = useTranslation(['management', 'navigation']);
  const { kind, root } = useWorkspace();
  const listPath = root + '/audit';
  const [params] = useSearchParams();
  const title = t('navigation:pages.audit');
  const record = params.get('record') ?? undefined;

  const memberBack = record ? { to: memberAuditPath(undefined, listPath), label: t('personalAudit.back') } : undefined;
  if (kind === 'personal') {
    return <PageContainer back={memberBack} title={title} breadcrumbs={[{ title: t('navigation:pages.account'), path: '/account' }, { title }]}>
      <MemberAudit id={record} listPath={listPath} />
    </PageContainer>;
  }
  if (params.get('tab') === 'personal') {
    return <PageContainer back={memberBack} title={title} breadcrumbs={[{ title }]}>
      <AuditTabs listPath={listPath} personal />
      <Box role="tabpanel" id="personal-audit-panel" aria-labelledby="personal-audit-tab">
        <MemberAudit id={record} listPath={listPath} />
      </Box>
    </PageContainer>;
  }

  const operation = params.get('operation');
  if (operation) {
    return <OperationDetail key={operation} id={operation.toLowerCase()} task={params.get('task')} listTitle={title} listPath={listPath} />;
  }
  return <ManagementAudit key={listPath} listPath={listPath} title={title} />;
}

function AuditTabs({ listPath, personal = false }: { listPath: string; personal?: boolean }) {
  const { t } = useTranslation(['management', 'navigation']);
  return <Tabs value={personal ? 'personal' : 'management'} aria-label={t('navigation:pages.audit')}>
    <Tab component={Link} to={listPath} value="management" label={t('audit.managementRecords')}
      id="management-audit-tab" aria-controls="management-audit-panel" />
    <Tab component={Link} to={memberAuditPath(undefined, listPath)} value="personal" label={t('personalAudit.title')}
      id="personal-audit-tab" aria-controls="personal-audit-panel" />
  </Tabs>;
}

function ManagementAudit({ listPath, title }: { listPath: string; title: string }) {
  const { t } = useTranslation('management');
  const { zone, format } = useAccountTime();
  const resultLabel = useAuditResult();
  const { actingOrgId: organization } = useWorkspace();
  const navigate = useNavigate();
  const actionLabel = useActivityActionLabel();
  const actions = t('personalAudit.actions', { returnObjects: true });
  const compact = useMediaQuery((theme: Theme) => theme.breakpoints.down('sm'));
  const [fromInput, setFrom] = useState<LocalTime>({ value: '' });
  const [toInput, setTo] = useState<LocalTime>({ value: '' });
  const [outcome, setOutcome] = useState('');
  const action = useTextFilter(96);
  const from = resolveLocalTime(fromInput, zone);
  const to = resolveLocalTime(toInput, zone);
  const end = to ? Date.parse(to) : Date.now();
  const duration = from ? end - Date.parse(from) : 30 * day;
  const invalidRange = duration <= 0 || duration > 365 * day;
  const invalidTime = invalidRange || (fromInput.value !== '' && !from) || (toInput.value !== '' && !to);
  const filters = {
    ...(from && { from }),
    ...(to && { to }),
    ...(action.value && { action: action.value }),
    ...(outcome && { outcome }),
  };
  const csv = useCSVDownload();
  const query = useCursorPage<AuditEntry>(invalidTime ? null : scoped('audit', organization, filters), 'limit');
  const cursorExpired = query.error instanceof ApiError && query.error.status === 400 && query.first;
  const filtered = Boolean(fromInput.value || toInput.value || action.field.value || outcome);
  const canExport = !invalidTime && !action.pending && duration <= 30 * day;

  function applyPreset(days: number) {
    const until = Math.floor(Date.now() / 60_000) * 60_000;
    setFrom(localTimeFor(new Date(until - days * day), zone));
    setTo(localTimeFor(new Date(until), zone));
  }

  function download() {
    if (!canExport) return;
    const range = localTimeFor(from ? new Date(from) : new Date(end - 30 * day), zone).value.slice(0, 10) +
      '_' + localTimeFor(new Date(end), zone).value.slice(0, 10);
    void csv.download((cursor) => scoped('audit/export', organization, { ...filters, cursor, limit: '100' }),
      `openauth-audit-${organization || 'system'}-${range}.csv`);
  }

  const outcomeChip = (value: AuditEntry['outcome']) => <StatusChip state={value} label={resultLabel(value)} />;
  const rows = query.data?.data ?? empty;

  const columns = useMemo<GridColDef<AuditEntry>[]>(() => [
    { field: 'occurred_at', headerName: t('audit.time'), minWidth: 216, valueFormatter: format, sortComparator: compareInstants },
    { field: 'action', headerName: t('audit.action'), minWidth: 190, flex: 1, valueFormatter: (value: string) => actionLabel(value) },
    {
      field: 'outcome', headerName: t('audit.outcome'), minWidth: 95,
      valueFormatter: (outcome: AuditEntry['outcome']) => resultLabel(outcome),
      renderCell: ({ row }) => <StatusChip state={row.outcome} label={resultLabel(row.outcome)} />,
    },
    { field: 'result_code', headerName: t('audit.resultCode'), minWidth: 160, valueFormatter: (code: string) => resultLabel(code) },
    { field: 'field', headerName: t('audit.changes'), minWidth: 180, valueFormatter: (field?: string) => field ? resultLabel(field) : t('audit.noDetail') },
    { field: 'actor_id', headerName: t('audit.actor'), minWidth: 170 },
    { field: 'subject_id', headerName: t('audit.subject'), minWidth: 170 },
    { field: 'scope_org_id', headerName: t('audit.scope'), minWidth: 170 },
    recordActions<AuditEntry>(t('fields.actions'), ({ operation_id }) => operation_id ? [{
      id: 'operation', icon: <ReceiptLongOutlined />, label: t('audit.openOperation'), onClick: () => void navigate(operationPath(listPath, operation_id)),
    }] : [], 'operation'),
  ], [listPath, navigate, t, format, actionLabel, resultLabel]);

  return (
    <PageContainer title={title} breadcrumbs={[{ title }]} onRefresh={query.reload}>
      <AuditTabs listPath={listPath} />
      <Stack spacing={2} role="tabpanel" id="management-audit-panel" aria-labelledby="management-audit-tab">
        <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
          <Button variant="outlined" size="small" onClick={() => applyPreset(1)}>{t('audit.recent24Hours')}</Button>
          <Button variant="outlined" size="small" onClick={() => applyPreset(7)}>{t('audit.recent7Days')}</Button>
          <Button variant="outlined" size="small" onClick={() => applyPreset(30)}>{t('audit.recent30Days')}</Button>
        </Stack>
        <Box sx={{
          display: 'grid',
          gridTemplateColumns: { xs: 'minmax(0, 1fr)', sm: 'repeat(2, minmax(0, 1fr))', lg: 'repeat(4, minmax(0, 1fr))' },
          alignItems: 'start', gap: 1.5,
        }}>
          <DateTimeField label={t('audit.from')} name="from" input={fromInput} onChange={setFrom} />
          <DateTimeField label={t('audit.to')} name="to" input={toInput} onChange={setTo} />
          <Field label={t('audit.action')} name="action" helperText=" " {...action.field}
            slotProps={{ htmlInput: { ...action.field.slotProps.htmlInput, list: 'audit-actions' } }} />
          <datalist id="audit-actions">{Object.keys(actions).map(code =>
            <option key={code} value={code} label={actionLabel(code)} />)}</datalist>
          <Field label={t('audit.outcome')} name="outcome" select value={outcome}
            onChange={(event) => setOutcome(event.target.value)} helperText=" " slotProps={{ select: { displayEmpty: true } }}>
            {option('', t('audit.anyOutcome'))}
            {(['success', 'denied', 'error'] as const).map((value) => option(value, resultLabel(value)))}
          </Field>
        </Box>
        {invalidRange && <Alert severity="warning">{t('audit.rangeError')}</Alert>}
        {filtered && <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 0.75 }}>
          {Object.values({ ...(from && { from: format(from) }), ...(to && { to: format(to) }), ...(action.value && { action: actionLabel(action.value) }),
            ...(outcome && { outcome: t(`audit.outcomes.${outcome as AuditEntry['outcome']}`) }) }).map((label, index) => <Chip key={index} size="small" label={label}
            sx={{ minWidth: 0, maxWidth: '100%' }} />)}
          <Button size="small" onClick={() => { setFrom({ value: '' }); setTo({ value: '' }); setOutcome(''); action.reset(); }}>{t('audit.clearFilters')}</Button>
        </Stack>}
        <Stack direction="row" useFlexGap sx={{ justifyContent: 'space-between', flexWrap: 'wrap', alignItems: 'center', gap: 1 }}>
          {query.data && <Typography variant="body2" color="text.secondary" role="status">{t('audit.pageCount', { count: rows.length })}</Typography>}
          <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 1, ml: 'auto' }}>
            <Typography variant="caption" color="text.secondary">{t('audit.exportRange', {
              range: from || to ? format(from ?? new Date(end - 30 * day).toISOString()) + ' — ' + format(new Date(end).toISOString()) : t('audit.recent30Days'),
            })}</Typography>
            <Button variant="outlined" disabled={!canExport || csv.busy} onClick={download}>
              {t(csv.busy ? 'audit.exporting' : 'audit.exportRecords')}
            </Button>
          </Stack>
        </Stack>
        {!invalidTime && !canExport && !action.pending && <Alert severity="info">{t('audit.exportRangeLimit')}</Alert>}
        {csv.error !== undefined && <Failure error={csv.error} retry={canExport ? download : undefined} />}
        {cursorExpired ? <Alert severity="warning" action={<Button color="inherit" onClick={query.first}>{t('organizationSource.rosterFirstPage')}</Button>}>
          {t('workspace.cursorExpired')}
        </Alert> : !invalidTime && (compact ? <Resource query={query}>{({ data }) => data.length ?
          <Stack ref={query.listStart} spacing={1}>{data.map((row) => <Section key={row.id} title={actionLabel(row.action)} action={outcomeChip(row.outcome)}>
            <RecordFields fields={[
              { label: t('audit.time'), value: format(row.occurred_at) },
              { label: t('audit.actor'), value: row.actor_id },
              { label: t('audit.subject'), value: row.subject_id },
              { label: t('audit.scope'), value: row.scope_org_id },
              ...(row.registration_id ? [{ label: t('audit.registration'), value: row.registration_id }] : []),
              { label: t('audit.resultCode'), value: resultLabel(row.result_code) },
              { label: t('audit.changes'), value: row.field ? resultLabel(row.field) : t('audit.noDetail') },
            ]} />
            {row.operation_id && <Button component={Link} to={operationPath(listPath, row.operation_id)}
              sx={{ alignSelf: 'start' }}>{t('audit.openOperation')}</Button>}
          </Section>)}</Stack> : <Alert severity="info">{t('personalAudit.empty')}</Alert>}</Resource>
          : <RecordsGrid rows={rows} columns={columns} loading={query.loading} error={query.error} onRefresh={query.reload}
            paging={{ ...query, loading: query.loading || action.pending }}
            rowPath={(row) => row.operation_id ? operationPath(listPath, row.operation_id) : undefined} />)}
        {compact && !invalidTime && !cursorExpired && <CursorControls {...query} loading={query.loading || action.pending} />}
      </Stack>
    </PageContainer>
  );
}

function useAuditResult() {
  const { t, i18n } = useTranslation('management');
  const domain = useDomainLabel();
  return (code: string) => {
    const value = domain(code);
    if (value !== code) return value;
    const error = i18n.getResource(i18n.resolvedLanguage ?? i18n.language, 'errors', 'codes.' + code);
    return typeof error === 'string' ? error : t('audit.unknownResult', { code });
  };
}

function OperationDetail({ id, task, listTitle, listPath }: { id: string; task: string | null; listTitle: string; listPath: string }) {
  const { t } = useTranslation('management');
  const resultLabel = useAuditResult();
  const { actingOrgId: organization } = useWorkspace();
  const query = useResource<Result>(scoped('operations/' + encodeURIComponent(id), organization, { view: 'work' }));
  const list = { title: listTitle, path: listPath };
  const receipt = { title: t('audit.receipt'), path: operationPath(listPath, id) };

  if (task) {
    return (
      <RecordPage title={t('audit.taskDetail')} parent={receipt} ancestors={[list]}>
        <TaskDetail key={task} id={task} operation={id} reload={query.reload} />
      </RecordPage>
    );
  }

  return (
    <RecordPage title={receipt.title} parent={list} onRefresh={query.reload}>
      <Resource query={query} loadingShape="fields">{(result) => (
        <Stack spacing={2}>
          <RecordFields fields={[
            { label: t('audit.operationId'), value: id },
            { label: t('fields.state'), value: <StatusChip state={result.state} label={resultLabel(result.state)} /> },
          ]} />
          {result.delivery && (
            <>
              <Typography>{t('audit.delivery', result.delivery)}</Typography>
              {!!result.delivery.unconfirmed_closed_events && <Alert severity="warning">{t('applications.lifecycle.closedUnconfirmed')}</Alert>}
              {result.delivery.pending_event_tasks?.map((taskId) =>
                <Button key={taskId} component={Link} to={operationPath(listPath, id, taskId)}
                  sx={{ alignSelf: 'flex-start', textAlign: 'left', overflowWrap: 'anywhere' }}>{t('audit.eventTask', { id: taskId })}</Button>
              )}
              {result.delivery.mail?.map((mail) => <Typography key={mail.id} component="div">
                {t('audit.mail', { state: resultLabel(mail.state), attempts: mail.attempts })} {mail.last_error_code ? resultLabel(mail.last_error_code) : ''}
                <Button component={Link} to={operationPath(listPath, id, mail.id)}>{t('audit.task')}</Button>
              </Typography>)}
            </>
          )}
        </Stack>
      )}</Resource>
    </RecordPage>
  );
}

function TaskDetail({ id, operation, reload }: { id: string; operation: string; reload: () => void }) {
  const { format } = useAccountTime();
  const { t } = useTranslation('management');
  const resultLabel = useAuditResult();
  const { actingOrgId: organization } = useWorkspace();
  const taskPath = 'tasks/' + encodeURIComponent(id);
  const task = useResource<{ operation_id: string; state: string; attempts: number; target_version: string; next_attempt_at: string; last_error_code?: string }>(
    scoped(taskPath, organization),
  );

  return (
    <Resource query={task} loadingShape="fields">{(info) => info.operation_id === operation ? (
      <Stack spacing={2}>
        <RecordFields fields={[
          { label: t('audit.taskId'), value: id },
          { label: t('fields.state'), value: <StatusChip state={info.state} label={resultLabel(info.state)} /> },
        ]} />
        <Typography>{t(info.state === 'reconciled' ? 'audit.taskReconciled' : 'audit.taskState', {
          state: resultLabel(info.state), attempts: info.attempts, at: format(info.next_attempt_at),
        })}</Typography>
        {info.last_error_code && <Typography>{resultLabel(info.last_error_code)}</Typography>}
        {info.state === 'pending' && <Box sx={{ maxWidth: '40rem' }}>
          <MutationForm endpoint={'/management/' + taskPath + '/retry'} action={t('audit.retryTask')}
            fields={() => ({ acting_org_id: organization, expected_version: info.target_version })} onSuccess={() => { task.reload(); reload(); }}
            onConflict={task.reload} lookupReceipt />
        </Box>}
      </Stack>
    ) : <RecordMissing />}</Resource>
  );
}
