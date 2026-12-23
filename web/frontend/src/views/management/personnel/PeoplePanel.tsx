import { useEffect, useId, useState, type FormEvent } from 'react';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import ChevronRightRounded from '@mui/icons-material/ChevronRightRounded';
import ExpandMoreRounded from '@mui/icons-material/ExpandMoreRounded';
import { useTranslation } from 'react-i18next';
import { ApiError } from '../../../api/client';
import type { CursorPage } from '../../../api/management';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import Section from '../../../components/common/Section';
import DateTimeField from '../../../components/forms/DateTimeField';
import Field from '../../../components/forms/Field';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import { useTextFilter } from '../../../hooks/useTextFilter';
import { useAccountTime } from '../../../time/useAccountTime';
import { resolveLocalTime, type LocalTime } from '../../../time/calendar';
import { download, permissionLost, queryPersonnel, usePersonnelPage, usePersonnelQuery, useScopeError } from './api';
import Draft from './Draft';
import { RequestFiles } from './Files';
import { factKinds, formText, usePersonnelLabel, type PersonRecord, type PersonnelFilters } from './model';
import { FactList, PersonnelList, PersonnelStatus, RecordSummary, TimeNotes } from './Presentation';
import type { PeoplePage, PersonnelPanelProps } from './panel';

type PersonPage = Exclude<PeoplePage, { mode: 'list' }>;

export default function PeoplePanel(props: PersonnelPanelProps & { page?: PeoplePage }) {
  const { t } = useTranslation(['personnel', 'management']);
  const { scope, fields, refresh, actions, onPermissionLost, page, openPage } = props;
  const label = usePersonnelLabel();
  const { zone, format } = useAccountTime();
  const dialogs = useDialogs();
  const filterId = useId();
  const search = useTextFilter(160);
  const [expanded, setExpanded] = useState(false);
  const [state, setState] = useState('');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [asOf, setAsOf] = useState<LocalTime>({ value: '' });
  const employment = fields.includes('employment');
  const history = fields.includes('history');
  const instant = history ? resolveLocalTime(asOf, zone) : undefined;
  const invalidDates = employment && Boolean(from && to && to < from);
  const invalidTime = history && Boolean(asOf.value && !instant);
  const valid = !invalidDates && !invalidTime;
  const filter: PersonnelFilters = {
    search: search.value, state,
    ...(employment && { from, to }),
    ...(instant && { as_of: instant }),
  };
  // Keep list state in this component while a detail page or another tab is
  // open. Only an active, valid list should issue a list query.
  const rows = usePersonnelPage<PersonRecord>(scope, 'people', filter, page?.mode === 'list' && valid, refresh);
  useScopeError(rows.error, onPermissionLost);

  function reset() {
    search.reset();
    setState('');
    setFrom('');
    setTo('');
    setAsOf({ value: '' });
  }

  async function exportRecords() {
    if (!await dialogs.confirm(t('people.exportConfirm'), { title: t('people.export'), okText: t('people.export') })) return;
    await actions.run(async () => {
      const data: PersonRecord[] = [];
      let cursor: string | undefined;
      do {
        const batch = await queryPersonnel<CursorPage<PersonRecord>>(scope, 'export', { ...filter, cursor });
        data.push(...batch.data);
        cursor = batch.next_cursor;
      } while (cursor);
      download(new Blob([JSON.stringify({ data }, null, 2)], { type: 'application/json' }), 'personnel.json');
    });
  }

  if (!page) return null;
  if (page.mode !== 'list') return <PersonPanel key={page.mode + ':' + page.id} {...props} page={page} />;

  const activeFilters = [search.value, state && label(state), employment && from && t('people.from') + ' · ' + from,
    employment && to && t('people.to') + ' · ' + to, instant && format(instant)].filter(Boolean);
  const exportAction = fields.includes('export') && <Button variant="outlined" size="small"
    disabled={!valid || search.pending || rows.loading || Boolean(rows.error)} onClick={() => void exportRecords()}>{t('people.export')}</Button>;

  return <Section title={t('people.title')} action={exportAction}>
    <Typography variant="body2" color="text.secondary">{t('people.description')}</Typography>
    <Accordion expanded={expanded} onChange={(_, open) => setExpanded(open)} variant="outlined" disableGutters>
      <AccordionSummary expandIcon={<ExpandMoreRounded />} id={filterId} aria-controls={filterId + '-fields'}>
        {t('management:approvals.activeFilters', { count: activeFilters.length })}
      </AccordionSummary>
      <AccordionDetails>
        <Stack spacing={1.5}>
          <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'repeat(2,minmax(0,1fr))' } }}>
            <Field name="search" label={t('people.search')} {...search.field} />
            <Field name="state" select label={t('people.state')} value={state} onChange={event => setState(event.target.value)}
              slotProps={{ select: { displayEmpty: true } }}>
              <MenuItem value="">{t('people.all')}</MenuItem>
              {['missing', 'unverified', 'verified'].map(value => <MenuItem key={value} value={value}>{label(value)}</MenuItem>)}
            </Field>
            {employment && <>
              <Field name="from" type="date" label={t('people.from')} value={from} onChange={event => setFrom(event.target.value)} />
              <Field name="to" type="date" label={t('people.to')} value={to} onChange={event => setTo(event.target.value)} error={invalidDates} />
            </>}
            {history && <DateTimeField name="as_of" label={t('people.asOf')} seconds input={asOf} onChange={setAsOf} />}
          </Box>
          <Button sx={{ alignSelf: 'flex-start' }} onClick={reset}>{t('people.reset')}</Button>
        </Stack>
      </AccordionDetails>
    </Accordion>
    {activeFilters.length > 0 && <Stack direction="row" useFlexGap spacing={1} sx={{ flexWrap: 'wrap' }}>
      {activeFilters.map((value, index) => <Chip key={index} label={value} size="small" sx={{ maxWidth: '100%' }} />)}
    </Stack>}
    {invalidDates && <Alert severity="warning">{t('people.invalidDates')}</Alert>}
    {invalidTime && <Alert severity="warning">{t('draft.invalidTime')}</Alert>}
    {valid && <>
      <Box ref={rows.listStart} sx={{ minWidth: 0, scrollMarginTop: 'calc(var(--page-title-height, 0px) + 16px)' }}>
        <Resource query={rows}>{({ data }) => data.length ? <PersonnelList key={rows.pageKey} label={t('people.title')}><List disablePadding>
          {data.map(person => <ListItem key={person.person_id} disablePadding divider>
            <ListItemButton onClick={() => openPage({ tab: 'people', mode: 'detail', id: person.person_id, asOf: instant })}
              sx={{ px: 1, py: 1, gap: 1, flexWrap: 'wrap' }}
              aria-label={t('people.open') + ' · ' + person.name + ' #' + person.person_id.slice(-8) + ' ' + label(person.state)}>
              <ListItemText primary={person.name} secondary={'#' + person.person_id.slice(-8)}
                sx={{ m: 0, minWidth: 'min(8rem, 100%)', overflowWrap: 'anywhere' }} />
              <PersonnelStatus state={person.state} />
              <ChevronRightRounded color="action" fontSize="small" />
            </ListItemButton>
          </ListItem>)}
        </List></PersonnelList> : <Alert severity="info">{t('people.none')}</Alert>}</Resource>
      </Box>
      <CursorControls {...rows} />
    </>}
  </Section>;
}

function PersonPanel({ page, ...props }: PersonnelPanelProps & { page: PersonPage }) {
  const { t } = useTranslation('personnel');
  const { scope, fields, role, grant, refresh, actions, onPermissionLost, openPage } = props;
  const { format } = useAccountTime();
  const { id, mode, asOf, revision } = page;
  const history = fields.includes('history');
  const editing = mode === 'change' || mode === 'position';
  const draftAllowed = factKinds.some(kind => fields.includes(kind)) && (mode === 'position' ? role === 'duty' : role === 'editor');
  const allowed = (!editing || draftAllowed && !asOf && !revision) &&
    (history || mode !== 'history' && !asOf && !revision);
  const query = usePersonnelQuery<CursorPage<PersonRecord>>(scope, history ? 'history' : 'people', {
    person_id: id, ...(asOf && { as_of: asOf }), revision: mode === 'history' ? revision || '0' : '0',
  }, allowed, refresh);
  const person = query.data?.data[0];
  useScopeError(query.error, onPermissionLost);
  const fileAccess = fields.includes('files') && history && !grant?.scope.org_id && !scope.duty_id;

  if (!allowed) return <Alert severity="warning">{t('workspace.noMatter')}</Alert>;

  if (editing) return <PersonDraft {...props} mode={mode} query={query} />;

  const canDraft = mode === 'detail' && !asOf && (role === 'editor' || role === 'duty') && factKinds.some(kind => fields.includes(kind));
  function queryRevision(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const next = formText(new FormData(event.currentTarget), 'revision');
    if (next === revision) query.reload();
    else openPage({ ...page, revision: next });
  }

  return <>
    <Section title={t('people.record')}>
      {asOf && <Alert severity="info">{t('people.asOfNote', { time: format(asOf) })}</Alert>}
      {mode === 'history' && <Box component="form" onSubmit={queryRevision} sx={{
        display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'minmax(0,1fr) auto' },
        maxWidth: '30rem', alignItems: 'end',
      }}>
        <Field key={revision || person?.version || ''} label={t('people.revision')} name="revision" required
          defaultValue={revision || (person?.version !== '0' ? person?.version : '')} type="text" disabled={query.loading}
          slotProps={{ htmlInput: { inputMode: 'numeric', pattern: '[1-9][0-9]*', maxLength: 20 } }} />
        <Button type="submit" variant="outlined" disabled={query.loading}
          sx={{ whiteSpace: 'nowrap', justifySelf: 'start' }}>{t('people.showRevision')}</Button>
      </Box>}
      {revision && <Alert severity="info">{t('people.oldNote', { revision })}</Alert>}
      <Resource query={query} loadingShape="fields">{() => person
        ? <RecordSummary person={person} /> : <Alert severity="info">{t('people.missingDetail')}</Alert>}</Resource>
      {mode === 'detail' && person && !query.error && <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap' }}>
        {history && person.version !== '0' && <Button variant="outlined" disabled={query.loading}
          sx={{ whiteSpace: 'nowrap' }} onClick={() => openPage({ tab: 'people', mode: 'history', id, asOf })}>{t('people.showRevision')}</Button>}
        {canDraft && (person.version === '0' && !fields.includes('employment')
          ? <Alert severity="info">{t('draft.positionNoStage')}</Alert>
          : <Button variant="contained" disabled={query.loading} sx={{ whiteSpace: 'nowrap' }}
            onClick={() => openPage({ tab: 'people', mode: role === 'duty' ? 'position' : 'change', id })}>
            {t(role === 'duty' ? 'people.preparePosition' : 'people.prepare')}
          </Button>)}
      </Stack>}
    </Section>
    {person && !query.error && <Section title={t(history ? 'people.historyFacts' : 'people.facts')}>
      <FactList facts={person.facts} />
      <TimeNotes />
      {fileAccess && person.source_request_id && <RequestFiles key={person.source_request_id} scope={scope} requestId={person.source_request_id}
        refresh={refresh} actions={actions} onPermissionLost={onPermissionLost} />}
    </Section>}
  </>;
}

function PersonDraft({ mode, query, ...props }: PersonnelPanelProps & {
  mode: 'change' | 'position';
  query: ReturnType<typeof usePersonnelQuery<CursorPage<PersonRecord>>>;
}) {
  const { t } = useTranslation('personnel');
  const { scope, fields, grant, refresh, actions, setDirty, onPermissionLost, completePage } = props;
  const person = query.data?.data[0];
  const [draft, setDraft] = useState<PersonRecord>();
  const unavailable = Boolean(query.data && !person) || permissionLost(query.error) || query.error instanceof ApiError && query.error.status === 404;
  const canStart = person && (person.version !== '0' || fields.includes('employment'));
  // Freeze the initially authorized snapshot. Reloading a changed version
  // must disable the original draft instead of silently rebasing it.
  useEffect(() => {
    if (unavailable) {
      setDraft(undefined);
      setDirty(false);
    } else if (!draft && canStart && !query.loading) setDraft(person);
  }, [unavailable, draft, canStart, person, query.loading, setDirty]);
  const visible = draft && !unavailable && (!query.error || !(query.error instanceof ApiError) || query.error.status >= 500);
  const stale = Boolean(draft && (!person || draft.version !== person.version || query.loading));

  return <Section title={t(mode === 'position' ? 'draft.titlePosition' : 'draft.title')}>
    <Resource query={query} loadingShape="fields">{() => !person
      ? <Alert severity="info">{t('people.missingDetail')}</Alert>
      : !canStart && !draft ? <Alert severity="warning">{t('draft.positionNoStage')}</Alert> : null}</Resource>
    {visible && draft && <>
      <Stack spacing={0.5} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
        <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{draft.name}</Typography>
        <Typography variant="body2" color="text.secondary">{t('people.person')} · {draft.person_id}</Typography>
        <Typography variant="body2" color="text.secondary">{t('people.revision')} · {draft.version}</Typography>
      </Stack>
      {stale && <Alert severity="warning">{t('draft.stale')}</Alert>}
      <Draft person={draft} scope={scope} fields={fields} grant={grant} refresh={refresh}
        disabled={stale} actions={actions} setDirty={setDirty} onPermissionLost={onPermissionLost}
        onSubmitted={id => completePage({ tab: 'requests', mode: 'detail', id })} />
    </>}
  </Section>;
}
