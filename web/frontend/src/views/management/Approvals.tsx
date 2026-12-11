import { useAccountTime } from '../../time/useAccountTime';
import { useEffect, useEffectEvent, useState, type ReactElement } from 'react';
import AddRounded from '@mui/icons-material/AddRounded';
import CheckRounded from '@mui/icons-material/CheckRounded';
import CloseRounded from '@mui/icons-material/CloseRounded';
import UndoRounded from '@mui/icons-material/UndoRounded';
import ExpandMoreRounded from '@mui/icons-material/ExpandMoreRounded';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Chip from '@mui/material/Chip';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { EMPTY_ID, scoped, type Approval, type Result } from '../../api/management';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import CursorControls from '../../components/common/CursorControls';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import RecordPage, { RecordActionButtons, RecordFields, RecordMissing, recordPath } from '../../components/common/RecordPage';
import RecordsGrid, { recordActions, type RecordAction } from '../../components/common/RecordsGrid';
import OperationResult from '../../components/common/OperationResult';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import { UserName } from '../../components/common/UserAvatar';
import DateTimeField from '../../components/forms/DateTimeField';
import MutationForm, { text } from '../../components/forms/MutationForm';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useResource } from '../../hooks/useResource';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useTextFilter } from '../../hooks/useTextFilter';
import { useWorkbenchSummary } from '../../hooks/useWorkbenchSummary';
import { useSession } from '../../router/session';
import { useWorkspace } from '../../router/workspaceContext';
import { MembershipRequest } from './Account';
import { ApprovalQueues } from './ActivationQueue';
import { compareInstants, resolveLocalTime, type LocalTime } from '../../time/calendar';

const empty: Approval[] = [];
const getRowId = (row: Approval) => row.id + ':' + row.side;
const kinds = ['register', 'join', 'transfer', 'assign_child', 'leave', 'resign', 'bootstrap'];
const states = ['pending', 'approved', 'rejected', 'withdrawn', 'expired', 'invalid'];
type Decision = 'approve' | 'reject' | 'accept' | 'withdraw';

export default function Approvals() {
  const { zone, format } = useAccountTime();
  const { t } = useTranslation(['management', 'common', 'navigation']);
  const label = useDomainLabel();
  const { me, reload: reloadSession } = useSession();
  const workspace = useWorkspace();
  const personal = workspace.kind === 'personal';
  const listPath = workspace.root + (personal ? '/requests' : '/approvals');
  const { requestId, side } = useParams();
  const [params, setParams] = useSearchParams();
  const compact = useMediaQuery((theme) => theme.breakpoints.down('sm'));
  const query = useResource<Approval[]>(requestId ? scoped('requests', workspace.actingOrgId, {
    view: personal ? 'personal' : 'work', request_id: requestId,
  }) : null);
  const navigate = useNavigate();
  const kindParam = params.get('kind') ?? '';
  const stateParam = params.get('state') ?? '';
  const kind = kinds.includes(kindParam) ? kindParam : '';
  const state = [...states, 'all'].includes(stateParam) ? stateParam : 'actionable';
  const [fromInput, setFrom] = useState<LocalTime>({ value: '' });
  const [toInput, setTo] = useState<LocalTime>({ value: '' });
  const from = resolveLocalTime(fromInput, zone);
  const to = resolveLocalTime(toInput, zone);
  const invalidTime = (fromInput.value !== '' && !from) || (toInput.value !== '' && !to) || Boolean(from && to && compareInstants(from, to) > 0);
  const search = useTextFilter(160);
  const [pendingOnly, setPendingOnly] = useState(false);
  const personalPage = '/management/requests/page?view=personal' + (pendingOnly ? '&state=pending' : '');
  const listQuery = useCursorPage<Approval>(requestId || invalidTime ? null : personal ? personalPage : scoped('requests/page', workspace.actingOrgId, {
    kind, q: search.value, ...(state === 'actionable' ? { actionable: 'true' } : { state: state === 'all' ? '' : state }),
    ...(from && { from }), ...(to && { to }),
  }));
  const summary = useWorkbenchSummary(workspace.kind, workspace.actingOrgId);
  const creating = personal && !me.system_admin && !requestId && params.get('action') === 'create';
  const [result, setResult] = useState<Result>();
  const [draft, setDraft] = useState({ key: '', reason: '' });
  const requests = query.data ?? empty;
  const rows = listQuery.data?.data ?? empty;
  const title = t(personal ? 'navigation:pages.personalRequests' : 'navigation:pages.approvals');
  const receipt = result && !params.has('decision') && <OperationResult result={result} onClose={() => setResult(undefined)} />;
  const personalCrumb = { title: t('navigation:pages.account'), path: '/account' };
  const activeFilters = [kind && label(kind), state !== 'actionable' && (state === 'all' ? t('filters.all') : label(state)),
    search.value, from && format(from), to && format(to)].filter(Boolean);
  const pendingCount = summary.data?.counts.requests_pending;

  function refresh() { query.reload(); summary.reload(); reloadSession(); }

  function setFilter(name: 'kind' | 'state', value: string) {
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      if (value) next.set(name, value);
      else next.delete(name);
      return next;
    }, { replace: true });
  }

  function resetFilters() {
    setParams({}, { replace: true });
    setFrom({ value: '' });
    setTo({ value: '' });
    search.reset();
  }

  function approvalPath(row: Approval) {
    return listPath + '/' + row.id + (personal ? '' : '/' + row.side);
  }

  function actionsFor(row: Approval): RecordAction[] {
    if (row.state !== 'pending') return [];
    const action = (decision: Decision, icon: ReactElement, color?: RecordAction['color']): RecordAction => ({
      id: decision, label: label(decision), icon, color, onClick: () => void navigate(recordPath(approvalPath(row), { decision })),
    });
    if (personal) return [
      ...(row.can_accept ? [action('accept', <CheckRounded />)] : []),
      ...(row.can_withdraw ? [action('withdraw', <UndoRounded />)] : []),
    ];
    return row.can_decide ? [action('approve', <CheckRounded />), action('reject', <CloseRounded />, 'error')] : [];
  }

  if (requestId) {
    const row = requests.find((request) => request.id === requestId.toLowerCase() && request.side === (side ?? ''));
    const decision = params.get('decision');
    const actions = row ? actionsFor(row) : [];
    const selected = actions.find(({ id }) => id === decision);
    const draftKey = [me.navigation_scope, listPath, requestId, side, decision].join('/');
    const reason = draft.key === draftKey ? draft.reason : '';
    const detailTitle = row ? t('approvals.requestSummary', { kind: label(row.kind), organization: row.organization }) : t('approvals.details');
    const list = { title, path: listPath };
    const parent = selected && row ? { title: detailTitle, path: approvalPath(row) } : list;
    const breadcrumbs = personal ? [personalCrumb] : [];
    return (
      <RecordPage title={selected?.label ?? detailTitle} parent={parent} ancestors={selected ? [...breadcrumbs, list] : breadcrumbs}
        onRefresh={refresh}>
        <Resource query={query} loadingShape="fields">{() => row ? (
          <Stack spacing={2}>
            <RecordFields fields={[
              { label: t('fields.requestType'), value: label(row.kind) },
              { label: t('fields.targetOrganization'), value: row.organization },
              { label: t('approvals.columns.applicant'), value: row.applicant
                ? <UserName user={{ display_name: row.applicant, avatar_thumbnail: row.avatar_thumbnail }}
                    label={[row.applicant, row.applicant_login_name].filter(Boolean).join(' · ')} />
                : row.applicant_login_name },
              { label: t('fields.state'), value: <StatusChip state={row.state} /> },
              ...(!personal ? [
                { label: t('approvals.columns.side'), value: label(row.side) },
                { label: t('workspace.sideDecision'), value: row.decision ? label(row.decision) : t('workspace.pendingDecision') },
              ] : []),
              ...(row.created_at ? [{ label: t('approvals.createdAt'), value: format(row.created_at) }] : []),
              ...(row.updated_at && row.updated_at !== row.created_at ? [{ label: t('approvals.updatedAt'), value: format(row.updated_at) }] : []),
              ...(row.is_applicant ? [{ label: t('approvals.applicantRelation'), value: t('approvals.ownRequest') }] : []),
              ...(row.reason && row.reason !== row.state ? [{ label: t('approvals.columns.outcome'), value: label(row.reason) }] : []),
            ]} />
            {!decision && actions.length > 0 && <RecordActionButtons actions={actions} emphasizeFirst />}
            {row.expires_at && <ApprovalDeadline expiresAt={row.expires_at} pending={row.state === 'pending'} onExpire={refresh} />}
            {row.impact && row.state === 'pending' && <ApprovalImpact row={row} />}
            {row.state === 'approved' && row.created_at && <Alert severity="success">{t('approvals.takenEffect')}</Alert>}
            {row.kind === 'bootstrap' && row.state === 'pending' && (
              <Alert severity="info">{t(row.candidate_accepted_at ? 'workspace.invitationAccepted' : 'workspace.invitationWaiting')}</Alert>
            )}
            {row.steps && <Section title={t('workspace.decisionProgress')}>
              {row.state === 'pending' && <Typography color="text.secondary">
                {t(row.steps_scope === 'workspace' ? 'approvals.pendingVisibleSteps' : 'approvals.pendingAllSteps', {
                  count: row.steps.filter((step) => !step.decision).length,
                })}
              </Typography>}
              <List dense disablePadding>
                {row.candidate_accepted_at && <ListItem disableGutters>
                  <ListItemText primary={t('workspace.accepted')} secondary={format(row.candidate_accepted_at)} />
                </ListItem>}
                {row.steps.map((step) => (
                  <ListItem key={step.side} disableGutters divider sx={{ gap: 1, flexWrap: 'wrap' }}>
                    <ListItemText primary={[label(step.side), step.organization].filter(Boolean).join(' · ')}
                      secondary={step.decided_at && format(step.decided_at)} sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
                    {step.decision ? <StatusChip state={step.decision === 'approve' ? 'approved' : 'rejected'} label={label(step.decision)} />
                      : <StatusChip state={row.state === 'pending' ? 'pending' : 'ended'}
                        label={t(row.state === 'pending' ? 'workspace.pendingDecision' : 'workspace.unhandledDecision')} />}
                  </ListItem>
                ))}
                {row.state === 'expired' && row.expires_at && <ListItem disableGutters>
                  <ListItemText primary={label('expired')} secondary={format(row.expires_at)} />
                </ListItem>}
              </List>
            </Section>}
            {!personal && me.system_admin && row.kind === 'bootstrap' && row.can_withdraw && (
              <Button component={Link} to={'/account/requests/' + row.id} sx={{ alignSelf: 'flex-start' }}>{t('workspace.applicantRequests')}</Button>
            )}
            {decision && !selected && <>
              <Alert severity="warning">{t('approvals.decisionUnavailable')}</Alert>
              {reason && <Field label={t('fields.note')} value={reason} multiline slotProps={{ input: { readOnly: true } }} />}
              <Button component={Link} to={approvalPath(row)} sx={{ alignSelf: 'flex-start' }}>{t('approvals.backToDetail')}</Button>
            </>}
            {selected && <Stack sx={{ maxWidth: '40rem' }}>
              <MutationForm key={draftKey} disabled={query.loading} stickyAction
                endpoint={'/management/requests/' + row.id + '/decisions'} action={t('approvals.confirmDecision')} lookupReceipt
                fields={(data) => ({
                  acting_org_id: personal ? EMPTY_ID : me.system_admin ? row.step_org_id : workspace.actingOrgId, side: row.side,
                  decision: selected.id, expected_version: row.version, reason: text(data, 'reason'),
                })}
                onConflict={refresh}
                onSuccess={(value) => {
                  setDraft({ key: '', reason: '' });
                  refresh();
                  void navigate(approvalPath(row), { replace: true });
                  setResult(value);
                }}>
                <Field name="reason" label={t('fields.note')} required multiline minRows={2} value={reason}
                  onChange={(event) => setDraft({ key: draftKey, reason: event.target.value })}
                  slotProps={{ htmlInput: { maxLength: 1000 } }} />
              </MutationForm>
            </Stack>}
          </Stack>
        ) : <RecordMissing />}</Resource>
        {receipt}
      </RecordPage>
    );
  }

  if (creating) return (
    <RecordPage title={t('account.request.title')} parent={{ title, path: listPath }} ancestors={[personalCrumb]}>
      <Stack sx={{ maxWidth: '40rem' }}>
        <MembershipRequest onSuccess={(id) => {
          reloadSession();
          void navigate(listPath + '/' + id, { replace: true });
        }} />
      </Stack>
    </RecordPage>
  );

  const newRequest = personal && !me.system_admin && <Button variant="contained" startIcon={<AddRounded />} component={Link} to={recordPath(listPath, { action: 'create' })}
    sx={{ alignSelf: 'flex-start' }}>{t('account.request.title')}</Button>;
  const activity = (row: Approval) => row.state === 'pending' && row.kind === 'bootstrap' && !row.candidate_accepted_at
    ? t('approvals.awaitingAcceptance') : label(row.state);
  const step = (row: Approval) => row.state === 'pending' && row.pending_sides?.length && (row.kind !== 'bootstrap' || row.candidate_accepted_at)
    ? t('approvals.awaitingSides', { sides: row.pending_sides.map(label).join('、') }) : activity(row);

  return (
    <PageContainer title={title} breadcrumbs={[...(personal ? [personalCrumb] : []), { title }]} onRefresh={() => { listQuery.reload(); summary.reload(); }}>
      <Stack spacing={2}>
        {!personal && <>
          <ApprovalQueues />
          <Accordion defaultExpanded={!compact} variant="outlined" disableGutters>
            <AccordionSummary expandIcon={<ExpandMoreRounded />} id="approval-filters" aria-controls="approval-filter-fields">
              {t('approvals.activeFilters', { count: activeFilters.length })}
            </AccordionSummary>
            <AccordionDetails>
              <Stack spacing={2}>
                <Field label={t('approvals.search')} name="q" {...search.field} />
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                  <Field label={t('fields.requestType')} select value={kind} onChange={(event) => setFilter('kind', event.target.value)}
                    slotProps={{ select: { displayEmpty: true } }}>
                    {option('', t('filters.all'))}
                    {kinds.map((value) => option(value, label(value)))}
                  </Field>
                  <Field label={t('fields.state')} select value={state} onChange={(event) => setFilter('state', event.target.value === 'actionable' ? '' : event.target.value)}>
                    {option('actionable', t('approvals.tabs.pending'))}{option('all', t('filters.all'))}
                    {states.map((value) => option(value, label(value)))}
                  </Field>
                </Stack>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
                  <DateTimeField name="from" label={t('approvals.createdFrom')} input={fromInput} onChange={setFrom} />
                  <DateTimeField name="to" label={t('approvals.createdTo')} input={toInput} onChange={setTo} />
                </Stack>
                <Button onClick={resetFilters} sx={{ alignSelf: 'flex-start' }}>{t('approvals.resetFilters')}</Button>
              </Stack>
            </AccordionDetails>
          </Accordion>
          {activeFilters.length > 0 && <Stack direction="row" useFlexGap spacing={1} sx={{ flexWrap: 'wrap' }}>
            {activeFilters.map((text, index) => <Chip key={`${index}-${text}`} label={text} size="small"
              sx={{ maxWidth: '100%' }} />)}
          </Stack>}
          {invalidTime && <Alert severity="warning">{t('approvals.invalidTime')}</Alert>}
        </>}
        {!invalidTime && <>
          {newRequest}
          {personal && <Button aria-pressed={pendingOnly} variant={pendingOnly ? 'contained' : 'outlined'}
            sx={{ alignSelf: 'flex-start' }} onClick={() => setPendingOnly(!pendingOnly)}>{t('approvals.pendingOnly')}</Button>}
          {!listQuery.loading && !listQuery.error && <Typography role="status" color="text.secondary" variant="body2">
            {personal ? (pendingCount === undefined ? t('approvals.personalLoaded', { count: rows.length })
              : t('approvals.personalCount', { count: rows.length, pending: pendingCount })) : t('approvals.pageCount', { count: rows.length })}
          </Typography>}
          {!listQuery.loading && !listQuery.error && !rows.length && <Alert severity="info"
            action={!personal && (activeFilters.length ? <Button color="inherit" size="small" onClick={resetFilters}>{t('approvals.resetFilters')}</Button>
              : <Button color="inherit" size="small" onClick={() => setFilter('state', 'all')}>{t('approvals.showAll')}</Button>)}>
            {t(personal ? 'approvals.noPersonalRequests' : 'approvals.emptyResults')}
          </Alert>}
          {compact ? <Resource query={{ ...listQuery, data: listQuery.data === undefined ? undefined : rows }}>{() => (
            <Stack component="ul" spacing={1.5} sx={{ m: 0, p: 0, listStyle: 'none' }}>
              {rows.map((row) => <Card key={getRowId(row)} component="li" variant="outlined">
                <CardContent>
                  <Stack spacing={1} sx={{ overflowWrap: 'anywhere' }}>
                    <Typography component="h2" variant="subtitle1">{t('approvals.requestSummary', { kind: label(row.kind), organization: row.organization })}</Typography>
                    <span><StatusChip state={row.state} label={activity(row)} /></span>
                    {personal && step(row) !== activity(row) && <Typography variant="body2">{step(row)}</Typography>}
                    {!personal && <Stack direction="row" sx={{ alignItems: 'center', gap: 1, flexWrap: 'wrap', typography: 'body2', color: 'text.secondary' }}>
                      {row.applicant && <UserName user={{ display_name: row.applicant, avatar_thumbnail: row.avatar_thumbnail }} />}{label(row.side)}
                    </Stack>}
                    {row.updated_at && <Typography variant="body2" color="text.secondary">{format(row.updated_at)}</Typography>}
                    <Button component={Link} to={approvalPath(row)} sx={{ alignSelf: 'flex-start' }}>{t('approvals.details')}</Button>
                  </Stack>
                </CardContent>
              </Card>)}
            </Stack>
          )}</Resource> : (rows.length > 0 || listQuery.loading || listQuery.error !== undefined) &&
            <RecordsGrid rows={rows} getRowId={getRowId} loading={listQuery.loading} error={listQuery.error} onRefresh={listQuery.reload} rowPath={approvalPath}
              hideFooter paginationModel={{ page: 0, pageSize: 50 }}
              columns={[
                { field: 'kind', headerName: t('fields.requestType'), minWidth: 120, valueFormatter: label },
                { field: 'organization', headerName: t('fields.targetOrganization'), flex: 1, minWidth: 130 },
                { field: 'state', headerName: t('fields.state'), minWidth: 130, renderCell: ({ row }) => <StatusChip state={row.state} label={activity(row)} /> },
                ...(!personal ? [
                  { field: 'applicant', headerName: t('approvals.columns.applicant'), minWidth: 156, display: 'flex' as const,
                    renderCell: ({ row }: { row: Approval }) => row.applicant && <UserName user={{ display_name: row.applicant, avatar_thumbnail: row.avatar_thumbnail }} noWrap /> },
                  { field: 'side', headerName: t('approvals.columns.side'), minWidth: 105, valueFormatter: label },
                ] : [
                  { field: 'pending_sides', headerName: t('approvals.currentStep'), minWidth: 150, valueGetter: (_: unknown, row: Approval) => step(row) },
                  { field: 'updated_at', headerName: t('approvals.updatedAt'), minWidth: 210, valueFormatter: format },
                ]),
                recordActions(t('fields.actions'), actionsFor),
              ]} />}
          {listQuery.error && listQuery.first && <Button onClick={listQuery.first}>{t('approvals.firstPage')}</Button>}
          <CursorControls {...listQuery} />
        </>}
      </Stack>
    </PageContainer>
  );
}

function ApprovalDeadline({ expiresAt, pending, onExpire }: { expiresAt: string; pending: boolean; onExpire: () => void }) {
  const { t } = useTranslation('management');
  const { format } = useAccountTime();
  const [now, setNow] = useState(Date.now);
  const reload = useEffectEvent(onExpire);
  const remaining = Math.ceil((Date.parse(expiresAt) - now) / 60_000);
  const reached = remaining <= 0;

  useEffect(() => {
    if (!pending || reached) return;
    const check = () => setNow(Date.now());
    const timer = window.setInterval(check, 30_000);
    document.addEventListener('visibilitychange', check);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', check);
    };
  }, [pending, reached]);
  useEffect(() => { if (pending && reached) reload(); }, [expiresAt, pending, reached]);

  return <Typography variant="body2" color="text.secondary">
    {t('approvals.expiresAt', { at: format(expiresAt) })}
    {pending && (reached ? t('approvals.deadlinePassed') : t('approvals.minutesRemaining', { count: remaining }))}
  </Typography>;
}

function ApprovalImpact({ row }: { row: Approval }) {
  const { t } = useTranslation('management');
  const impact = row.impact;
  if (!impact) return null;

  const memberships = impact.retained_memberships?.map((relation) => relation.organization);
  const duties = impact.retained_duties?.map((relation) => relation.organization);
  const change = row.kind === 'bootstrap' && impact.bootstrap_membership ? 'bootstrapMember' : row.kind;
  const descriptions = {
    register: t('approvals.impact.register', { target: row.organization }),
    join: t('approvals.impact.join', { target: row.organization }),
    transfer: t('approvals.impact.transfer', { target: row.organization, source: impact.old_organization || t('approvals.impact.existingRelation') }),
    assign_child: t('approvals.impact.transfer', { target: row.organization, source: impact.old_organization || t('approvals.impact.existingRelation') }),
    leave: t('approvals.impact.leave', { target: row.organization }),
    resign: t('approvals.impact.resign', { target: row.organization }),
    bootstrap: t('approvals.impact.bootstrap', { target: row.organization }),
    bootstrapMember: t('approvals.impact.bootstrapMember', { target: row.organization }),
  };
  return <Section title={t('approvals.impact.title')}>
    {Object.hasOwn(descriptions, change) && <Typography>{descriptions[change as keyof typeof descriptions]}</Typography>}
    <RecordFields fields={[
      ...(impact.old_membership_id ? [{ label: t('account.request.previousMembership'), value: impact.old_organization }] : []),
      ...(impact.duty_id ? [{ label: t('account.request.departingDuty'), value: impact.old_organization }] : []),
      ...(memberships ? [{ label: t('approvals.impact.retainedMemberships'), value: memberships.join('、') || t('approvals.impact.none') }] : []),
      ...(duties ? [{ label: t('approvals.impact.retainedDuties'), value: duties.join('、') || t('approvals.impact.none') }] : []),
    ]} />
    {impact.retained_truncated && <Typography variant="body2">{t('approvals.impact.truncated')}</Typography>}
    <Typography variant="body2" color="text.secondary">{t('approvals.impact.eligibility')}</Typography>
  </Section>;
}
