import { useEffect, useState, type FormEvent } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { ApiError, post } from '../../../api/client';
import type { CursorPage } from '../../../api/management';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import Section from '../../../components/common/Section';
import Field from '../../../components/forms/Field';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import { useSession } from '../../../router/session';
import { queryPersonnel, usePersonnelPage, usePersonnelQuery, useScopeError, type PersonnelActions } from './api';
import { FileInput, maxPersonnelRequestFiles, RequestFiles } from './Files';
import { formText, usePersonnelLabel, type Impact, type PersonRecord, type PersonnelRequest, type Proposal } from './model';
import { DefinitionRows, FactList, ImpactPanel, Instant, PersonnelList, PersonnelStatus, TimeNotes } from './Presentation';
import type { PersonnelPanelProps, RequestsPage } from './panel';
import PersonnelSearchForm from './SearchForm';

type RequestsProps = PersonnelPanelProps & { view: 'tasks' | 'requests'; page?: RequestsPage };
type RequestRecordPage = Exclude<RequestsPage, { mode: 'list' }>;

export default function RequestsPanel(props: RequestsProps) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const { view, scope, refresh, onPermissionLost, openPage, page } = props;
  const activePage = page?.tab === view ? page : undefined;
  const [search, setSearch] = useState({ text: '', revision: 0 });
  const listQuery = usePersonnelPage<PersonnelRequest>(scope, view, { search: search.text }, activePage?.mode === 'list', refresh, search.revision);
  useScopeError(listQuery.error, onPermissionLost);

  if (!activePage) return null;
  if (activePage.mode !== 'list') return <RequestPage key={`${activePage.id}:${activePage.mode}`} {...props} page={activePage} />;

  const isTask = view === 'tasks';
  return <Section title={t(isTask ? 'workspace.tasks' : 'workspace.requests')}>
    <Box ref={listQuery.listStart} sx={{ scrollMarginTop: 'calc(var(--page-title-height, 0px) + 16px)' }}>
      <Typography variant="body2" color="text.secondary">{t(isTask ? 'requests.tasksIntro' : 'requests.requestsIntro')}</Typography>
    </Box>
    <PersonnelSearchForm label={t('lookup.requestSearch')} initial={search.text} loading={listQuery.loading}
      submit={text => setSearch(current => ({ text, revision: current.revision + 1 }))} />
    <Resource query={listQuery}>{({ data }) => data.length ? <PersonnelList key={listQuery.pageKey}
      label={t(isTask ? 'workspace.tasks' : 'workspace.requests')}>
      <List disablePadding>
        {data.map(row => <ListItem key={row.proposal.request_id} disableGutters divider sx={{
          alignItems: 'center', flexWrap: 'wrap', gap: 1, py: 1.25, overflowWrap: 'anywhere',
        }}>
          <Box sx={{ flex: '1 1 12rem', minWidth: 0 }}>
            <Typography sx={{ fontWeight: 600, overflowWrap: 'anywhere' }}>
              {Array.from(new Set(row.proposal.changes?.map(fact => fact.kind) ?? [])).map(label).join(' · ')}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {row.person_label} {t('requests.personShort', { suffix: row.proposal.person_id.slice(-8) })} · #{row.proposal.request_id.slice(-8)}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {t('requests.applicant')} · {row.applicant_label} #{row.applicant.slice(-8)}
              {row.reviewer && <> · {t('labels.reviewer')} · {row.reviewer_label} #{row.reviewer.slice(-8)}</>}
            </Typography>
            <Typography variant="caption" color="text.secondary">{t('requests.effective')} · <Instant value={row.proposal.effective_at} /></Typography>
          </Box>
          <PersonnelStatus state={row.state} />
          <Button variant="text" sx={{ flexShrink: 0, whiteSpace: 'nowrap' }} disabled={listQuery.loading}
            onClick={() => openPage({ tab: view, mode: 'detail', id: row.proposal.request_id })}>
            {t(isTask ? 'requests.check' : 'requests.open')}
          </Button>
        </ListItem>)}
      </List>
    </PersonnelList> : <Alert severity="info">{t(isTask ? 'requests.noTasks' : 'requests.noRequests')}</Alert>}</Resource>
    <CursorControls {...listQuery} />
  </Section>;
}

function RequestPage({ scope, view, fields, grant, role, refresh, actions, setDirty, onPermissionLost, openPage, completePage,
  page }: RequestsProps & { page: RequestRecordPage }) {
  const { t } = useTranslation('personnel');
  const { me } = useSession();
  const { id, mode } = page;
  const query = usePersonnelQuery<CursorPage<PersonnelRequest>>(scope, view, { request_id: id }, true, refresh);
  const row = query.data?.data[0];
  const item = row?.proposal;
  const subject = usePersonnelQuery<CursorPage<PersonRecord>>(scope, 'people', { person_id: item?.person_id },
    Boolean(item), refresh);
  useScopeError(query.error, onPermissionLost);
  useScopeError(subject.error, onPermissionLost);

  const detail = mode === 'detail';
  const canReview = view === 'tasks' && row?.state === 'pending' && row.applicant !== me.id && item?.person_id !== me.id && Boolean(row.impact);
  const canWithdraw = view === 'requests' && row?.state === 'pending' && row.applicant === me.id;
  const canCancel = view === 'requests' && row?.state === 'scheduled' && row.applicant === me.id && role === 'editor';
  const canOperate = (mode === 'review' && canReview) || (mode === 'withdraw' && canWithdraw) || (mode === 'cancel' && canCancel);
  const files = fields.includes('files') && !scope.duty_id && !grant?.scope.org_id &&
    (row?.state === 'pending' || fields.includes('history'));

  const ready = Boolean(row && item && !query.error);
  const pending = query.loading || actions.busy || actions.uncertain;
  return <>
    <Section title={t('requests.summary')} action={ready && row && <PersonnelStatus state={row.state} />}>
      <Resource query={query} loadingShape="fields">{() => row && item
        ? <>
          <DefinitionRows rows={[
            { label: t('requests.person'), value: subject.data?.data[0]?.name
              ? <Stack spacing={0.5}><Typography sx={{ fontWeight: 600 }}>{subject.data.data[0].name}</Typography><Typography variant="caption">{item.person_id}</Typography></Stack>
              : item.person_id },
            { label: t('requests.id'), value: item.request_id },
            { label: t('requests.effective'), value: <Instant value={item.effective_at} /> },
            ...(detail || mode === 'review' ? [
              { label: t('requests.applicant'), value: [row.applicant_label, row.applicant].join(' ') },
              ...(row.reviewer ? [{ label: t('labels.reviewer'), value: [row.reviewer_label, row.reviewer].join(' ') }] : []),
              { label: t('requests.deadline'), value: <Instant value={row.expires_at} /> },
              { label: t('requests.reason'), value: item.reason },
              { label: t('requests.basis'), value: item.basis },
            ] : []),
          ]} />
          {(detail || mode === 'review') && item.exclude && <Alert severity="info">{t('requests.excluded')}</Alert>}
          {(detail || mode === 'review') && item.cancel_id && <Alert severity="warning">{t('requests.cancels', { id: item.cancel_id })}</Alert>}
        </>
        : <Alert severity="info">{t('requests.noDetail')}</Alert>}</Resource>
    </Section>
    {ready && item && detail && <Section title={t('requests.changes')}>
      <FactList facts={item.changes} />
      <TimeNotes />
      {files && <RequestFiles scope={scope} requestId={item.request_id} refresh={refresh}
        actions={actions} onPermissionLost={onPermissionLost} />}
    </Section>}
    {ready && row?.impact && (detail || mode === 'review') && <Section title={t('draft.previewTitle')}>
      <ImpactPanel {...row.impact} />
      {!detail && <TimeNotes />}
    </Section>}
    {ready && detail && canReview && <Button variant="contained" sx={{ alignSelf: 'flex-start' }} disabled={pending}
      onClick={() => openPage({ tab: view, mode: 'review', id })}>{t('requests.reviewAction')}</Button>}
    {ready && detail && canWithdraw && <Button variant="outlined" color="error" sx={{ alignSelf: 'flex-start' }} disabled={pending}
      onClick={() => openPage({ tab: view, mode: 'withdraw', id })}>{t('requests.withdraw')}</Button>}
    {ready && detail && canCancel && <Button variant="outlined" color="warning" sx={{ alignSelf: 'flex-start' }} disabled={pending}
      onClick={() => openPage({ tab: view, mode: 'cancel', id })}>{t('requests.cancelTitle')}</Button>}
    {ready && !detail && !canOperate && <Alert severity="warning">{t('requests.actionUnavailable')}</Alert>}
    {ready && row && canOperate && (mode === 'review' || mode === 'withdraw') &&
      <DecisionForm key={`${row.proposal.request_id}:${row.version}:${row.impact?.conflict ?? ''}`} row={row} scope={scope} reviewer={mode === 'review'}
        canAttach={fields.includes('files') && !grant?.scope.org_id} actions={actions} setDirty={setDirty} disabled={pending}
        onDone={() => completePage(mode === 'review' ? { tab: view, mode: 'list' } : { tab: view, mode: 'detail', id })} />}
    {ready && row && canOperate && mode === 'cancel' &&
      <CancelRequest key={`${row.proposal.request_id}:${row.version}`} row={row} scope={scope}
        actions={actions} setDirty={setDirty} disabled={pending} onDone={requestId => completePage({ tab: view, mode: 'detail', id: requestId })} />}
  </>;
}

function DecisionForm({ row, scope, reviewer, canAttach, actions, setDirty, onDone, disabled }: {
  row: PersonnelRequest;
  scope: PersonnelPanelProps['scope'];
  reviewer: boolean;
  canAttach: boolean;
  actions: PersonnelActions;
  setDirty: (value: boolean) => void;
  disabled: boolean;
  onDone: () => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const dialogs = useDialogs();
  const [decision, setDecision] = useState('');
  const selected = reviewer ? decision : 'withdraw';
  const item = row.proposal;
  const full = (item.files?.length ?? 0) >= maxPersonnelRequestFiles;
  useEffect(() => () => setDirty(false), [setDirty]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled || !selected) return;
    const data = new FormData(event.currentTarget);
    const reason = formText(data, 'reason');
    const file = data.get('file');
    const action = reviewer ? t('requests.submitDecision') : t('requests.withdraw');
    const description = reviewer ? t('requests.confirmDecision', { decision: label(selected) }) : t('requests.withdrawHint');
    if (!await dialogs.confirm(description, { title: action, okText: action,
      severity: selected === 'approve' ? 'success' : 'warning' })) return;
    await actions.run(async () => {
      const files = reviewer && canAttach && !full && file instanceof File && file.size > 0
        ? [await actions.upload(file, { ...scope, request_id: item.request_id, person_id: item.person_id,
          category: 'decision', expected_version: row.version })] : [];
      await actions.change('decide', {
        request_id: item.request_id, grant_id: reviewer ? scope.grant_id : undefined,
        expected_version: row.version, decision: selected, reason, files,
      });
      setDirty(false);
      onDone();
    });
  }
  return <Section title={t(reviewer ? 'requests.decision' : 'requests.withdraw')}>
    <Stack component="form" spacing={2} sx={{ maxWidth: '44rem' }} inert={disabled}
      onSubmit={event => void submit(event)} onChange={() => setDirty(true)}>
      {reviewer ? <>
        <Field required select name="decision" label={t('requests.decision')} value={decision} onChange={event => setDecision(event.target.value)}>
          {!row.impact?.conflict && <MenuItem value="approve">{label('approve')}</MenuItem>}
          <MenuItem value="reject">{label('reject')}</MenuItem>
        </Field>
        {decision && <Alert severity={decision === 'approve' ? 'info' : 'warning'}>
          {t(decision === 'approve' ? 'requests.approveHint' : 'requests.rejectHint')}
        </Alert>}
        {canAttach && (full
          ? <Alert severity="info">{t('files.requestFull', { limit: maxPersonnelRequestFiles })}</Alert>
          : <FileInput>{t('files.chooseReview')}</FileInput>)}
      </> : <Alert severity="warning">{t('requests.withdrawHint')}</Alert>}
      <Field required name="reason" label={t('requests.decisionReason')} slotProps={{ htmlInput: { maxLength: 1000 } }} />
      <Button type="submit" variant="contained" color={selected === 'reject' || selected === 'withdraw' ? 'error' : 'primary'}
        disabled={!selected || disabled} sx={{ alignSelf: 'flex-start' }}>
        {t(reviewer ? 'requests.submitDecision' : 'requests.withdraw')}
      </Button>
    </Stack>
  </Section>;
}

function CancelRequest({ row, scope, actions, setDirty, onDone, disabled }: {
  row: PersonnelRequest;
  scope: PersonnelPanelProps['scope'];
  actions: PersonnelActions;
  setDirty: (value: boolean) => void;
  disabled: boolean;
  onDone: (id: string) => void;
}) {
  const { t } = useTranslation('personnel');
  const item = row.proposal;
  const [id] = useState(() => crypto.randomUUID());
  const [preview, setPreview] = useState<{ impact: Impact; payload: Proposal & PersonnelPanelProps['scope'] & { preview: string } }>();
  useEffect(() => () => setDirty(false), [setDirty]);
  useEffect(() => { setPreview(undefined); }, [row]);

  function check(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (disabled) return;
    const data = new FormData(event.currentTarget);
    void actions.run(async () => {
      const current = await queryPersonnel<CursorPage<PersonRecord>>(scope, 'people', { person_id: item.person_id });
      if (!current.data[0]) throw new ApiError(404);
      const body = {
        ...scope, person_id: item.person_id, expected_version: current.data[0].version, request_id: id,
        cancel_id: item.request_id, changes: item.changes, reason: formText(data, 'reason'),
        basis: t('requests.cancelBasis', { id: item.request_id }), effective_at: new Date().toISOString(),
      };
      const impact = await post<Impact>('/personnel/preview', body);
      setPreview({ impact, payload: { ...body, preview: impact.preview } });
    });
  }
  return <Section title={t('requests.cancelTitle')}>
    <Alert severity="info">{t('requests.cancelHint')}</Alert>
    <Stack component="form" spacing={2} sx={{ maxWidth: '44rem' }} inert={disabled} onSubmit={check}
      onChange={() => { setDirty(true); setPreview(undefined); }}>
      <Field required name="reason" label={t('requests.cancelReason')} slotProps={{ htmlInput: { maxLength: 1000 } }} />
      <Button type="submit" variant="outlined" sx={{ alignSelf: 'flex-start' }} disabled={disabled}>{t('requests.cancelPreview')}</Button>
    </Stack>
    {preview && <>
      <ImpactPanel {...preview.impact} />
      <Button variant="contained" sx={{ alignSelf: 'flex-start' }} disabled={disabled} onClick={() => void actions.run(async () => {
        const result = await actions.change('submit', preview.payload);
        setDirty(false);
        onDone(result.id);
      })}>{t('requests.cancelAction')}</Button>
    </>}
  </Section>;
}
