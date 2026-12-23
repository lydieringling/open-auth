import { useId, useRef, useEffect, useLayoutEffect, useState, type ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { ApiError, type ResponseWarning } from '../../../api/client';
import CopyValue from '../../../components/common/CopyValue';
import { Failure } from '../../../components/common/Feedback';
import { localTimeFor, resolveLocalTime, type LocalTime } from '../../../time/calendar';
import { useAccountTime } from '../../../time/useAccountTime';
import { PersonnelInputError, type PersonnelActions } from './api';
import { recordFields, shiftDay, usePersonnelLabel, type Fact, type Impact, type Period, type PersonRecord } from './model';

const colors: Record<string, 'success' | 'warning' | 'info' | 'error'> = {
  verified: 'success', employed: 'success', effective: 'success', active: 'success', confirmed: 'success',
  pending: 'warning', unverified: 'warning', paused: 'warning', conflict: 'warning',
  scheduled: 'info', staged: 'info', invalid: 'error', rejected: 'error', revoked: 'error',
};

export function PersonnelStatus({ state }: { state: string }) {
  const label = usePersonnelLabel();
  return <Chip size="small" variant="outlined" label={label(state)} color={colors[state] ?? 'default'} />;
}

export function Instant({ value }: { value?: string }) {
  const { format } = useAccountTime();
  return value ? <Box component="time" dateTime={value} title={value}>{format(value)}</Box> : '—';
}

export function initialInstant(value: string | undefined, zone: string): LocalTime {
  if (!value) return { value: '' };
  // The picker edits down to seconds. Keep the exact original separately
  // when a server value contains microseconds and its time is unchanged.
  return localTimeFor(new Date(value), zone, true);
}

export function readInstant(input: LocalTime, zone: string, original?: string) {
  if (!input.value) return undefined;
  const value = resolveLocalTime(input, zone);
  if (!value) throw new PersonnelInputError('draft.invalidTime');
  return original && Math.floor(Date.parse(original) / 1000) === Math.floor(Date.parse(value) / 1000)
    ? original : value;
}

export function CalendarInterval({ from, until }: { from?: string; until?: string }) {
  const { t } = useTranslation('personnel');
  if (!from) return '—';
  return <>{until ? t('facts.period', { from, until: shiftDay(until, -1) }) : t('facts.period', { from, until: t('facts.noEnd') })}</>;
}

export function InstantInterval({ from, until }: { from?: string; until?: string }) {
  const { t } = useTranslation('personnel');
  const { format } = useAccountTime();
  if (!from) return '—';
  return <Box component="span" title={[from, until].filter(Boolean).join(' / ')}>
    {until ? t('facts.instantPeriod', { from: format(from), until: format(until) }) : t('facts.starts', { from: format(from) }) + ' · ' + t('facts.noEnd')}
  </Box>;
}

export function DefinitionRows({ rows }: { rows: { label: string; value: ReactNode }[] }) {
  return <Stack component="dl" sx={{ m: 0, minWidth: 0 }}>
    {rows.map(({ label, value }, index) => <Box key={index} sx={{
      display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', sm: 'minmax(8em, 13em) minmax(0, 1fr)' },
      gap: { xs: 0.5, sm: 2 }, py: 1.1, borderBottom: 1, borderColor: 'divider',
      '&:last-of-type': { borderBottom: 0 }, overflowWrap: 'anywhere',
    }}>
      <Typography component="dt" variant="body2" color="text.secondary">{label}</Typography>
      <Box component="dd" sx={{ m: 0, minWidth: 0, typography: 'body2', fontWeight: 500 }}>{value}</Box>
    </Box>)}
  </Stack>;
}

function PeriodValue({ period, actual = false }: { period: Period; actual?: boolean }) {
  const { t } = useTranslation('personnel');
  if (period.kind === 'none') return <>{t('labels.none')}</>;
  const until = actual ? period.effective_until : period.until;
  return <CalendarInterval from={period.from} until={until} />;
}

export function RecordSummary({ person, personal = false }: { person: PersonRecord; personal?: boolean }) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const rows = recordFields.flatMap(key => {
    const field = person.fields?.[key];
    if (!field) return [];
    const value = field.value;
    let detail: ReactNode = key === 'position' && field.state === 'none' ? t('facts.positionNone') : label(field.state);
    if (typeof value === 'string' && value) detail = key === 'employment_status' ? label(value) : value;
    else if (Array.isArray(value)) detail = value.length ? <Stack spacing={0.75}>
      {value.map(appointment => <Box key={appointment.membership_id + appointment.from}>
        {appointment.state === 'none' ? t('facts.positionNone') : appointment.name}{appointment.code && ' · ' + appointment.code}
        <Typography variant="caption" component="div" color="text.secondary"><InstantInterval from={appointment.from} until={appointment.until} /></Typography>
      </Box>)}
    </Stack> : label(field.state);
    else if (value && typeof value === 'object') detail = key === 'contract_period' ? <Stack spacing={0.5}>
      <Typography variant="body2">{t('facts.signedPeriod')} · <PeriodValue period={value} /></Typography>
      <Typography variant="body2">{t('facts.actualPeriod')} · <PeriodValue period={value} actual /></Typography>
    </Stack> : <PeriodValue period={value} />;
    return [{ label: label(key), value: detail }];
  });
  return <Stack spacing={2}>
    <Stack direction="row" useFlexGap sx={{ gap: 1, alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
      <Typography component="h3" variant="subtitle1" sx={{ fontWeight: 600, overflowWrap: 'anywhere' }}>{person.name}</Typography>
      <PersonnelStatus state={person.state} />
    </Stack>
    {!personal && <Box sx={{ '& > dl': { maxWidth: '68rem' } }}>
      <DefinitionRows rows={[
        { label: t('people.person'), value: person.person_id },
        { label: t('people.revision'), value: person.version },
      ]} />
    </Box>}
    <DefinitionRows rows={rows} />
  </Stack>;
}

export function FactList({ facts, empty, actions }: {
  facts?: Fact[] | null; empty?: string; actions?: (fact: Fact) => ReactNode;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  if (!facts?.length) return <Typography variant="body2" color="text.secondary">{empty ?? t('people.noFacts')}</Typography>;
  return <Stack component="ul" spacing={1.5} sx={{ p: 0, m: 0, listStyle: 'none' }}>
    {facts.map(fact => {
      const detail = fact.position_none ? t('facts.positionNone') : fact.value || fact.contract?.number;
      return <Box component="li" key={fact.id} sx={{
        borderInlineStart: 2, borderColor: 'divider', pl: 1.5, py: 0.25, minWidth: 0, overflowWrap: 'anywhere',
      }}>
        <Stack direction="row" useFlexGap sx={{ alignItems: 'center', gap: 0.75, flexWrap: 'wrap' }}>
          <Typography sx={{ fontWeight: 600 }}>{label(fact.kind)}{detail && ' · ' + detail}</Typography>
          {fact.void && <PersonnelStatus state="voided" />}
          {actions?.(fact)}
        </Stack>
        {fact.from && <Typography variant="body2" color="text.secondary">
          {fact.kind === 'position' ? <InstantInterval from={fact.from} until={fact.until} /> : <CalendarInterval from={fact.from} until={fact.until} />}
        </Typography>}
        {fact.contract && <DefinitionRows rows={[
          { label: t('facts.contractType'), value: fact.contract.type },
          { label: t('facts.signedHire'), value: fact.contract.employment_start },
          { label: t('facts.signedPosition'), value: fact.contract.signed_position },
          { label: t('facts.signedPeriod'), value: <PeriodValue period={fact.contract.contract_period} /> },
          { label: t('facts.probation'), value: <PeriodValue period={fact.contract.probation_period} /> },
        ]} />}
      </Box>;
    })}
  </Stack>;
}

function PreviewWarnings({ warnings }: { warnings?: ResponseWarning[] }) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  return <>{warnings?.map(warning => <Alert key={warning.code + (warning.object_id ?? '')} severity="warning">
    {warning.code === 'signing_date_differs' ? t('draft.signingDateDiffers')
      : warning.code === 'outside_employment' ? t('draft.outsideEmployment') : t('draft.referToPersonnel')}
    {warning.kind && warning.object_id && <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
      {label(warning.kind)} · {warning.object_id}
    </Typography>}
  </Alert>)}</>;
}

export function ImpactPanel({ before, after, warnings, conflict, submitting = false }: Pick<Impact, 'before' | 'after' | 'warnings' | 'conflict'> & { submitting?: boolean }) {
  const { t } = useTranslation('personnel');
  return <Stack spacing={1}>
    {conflict && <Alert severity="warning">{t(`requests.conflict.${conflict}`)}</Alert>}
    <PreviewWarnings warnings={warnings} />
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'minmax(0,1fr)', md: 'repeat(2,minmax(0,1fr))' }, gap: 2 }}>
    {[{ title: t('draft.before'), facts: before, empty: t('draft.emptyBefore') },
      { title: t(conflict ? 'requests.changes' : submitting ? 'draft.afterApproval' : 'draft.after'), facts: after, empty: t('draft.emptyAfter') }].map(side =>
      <Box component="section" key={side.title} sx={{ p: 1.5, borderRadius: 1, border: 1, borderColor: 'divider', minWidth: 0 }}>
        <Typography component="h3" variant="subtitle2" color="text.secondary" sx={{ mb: 1.5 }}>{side.title}</Typography>
        <FactList facts={side.facts} empty={side.empty} />
      </Box>
    )}
  </Box></Stack>;
}

export function TimeNotes() {
  const { t } = useTranslation('personnel');
  const { zone } = useAccountTime();
  return <Typography variant="caption" color="text.secondary">{t('facts.calendar')} {t('facts.timeZone', { zone })}</Typography>;
}

export function PersonnelList({ children, label }: { children: ReactNode; label: string }) {
  const viewport = useRef<HTMLDivElement>(null);
  const [scrollable, setScrollable] = useState(false);
  useLayoutEffect(() => {
    const box = viewport.current;
    const list = box?.firstElementChild;
    if (!box || !list) return;
    const rows = Array.from(list.children);
    const limited = rows.length > 5;
    setScrollable(limited);
    if (!limited) {
      box.style.removeProperty('max-height');
      return;
    }
    // Rows can wrap at narrow widths, with zoom or a longer translation.
    // Calculate the height of five actual rows, keeping the footer outside.
    const measure = () => {
      const height = Math.ceil(rows[4].getBoundingClientRect().bottom - list.getBoundingClientRect().top) + 'px';
      if (box.style.maxHeight !== height) box.style.maxHeight = height;
    };
    const resize = new ResizeObserver(measure);
    resize.observe(list);
    rows.slice(0, 5).forEach(row => resize.observe(row));
    measure();
    return () => resize.disconnect();
  }, [children]);
  return <Box ref={viewport} role={scrollable ? 'region' : undefined} aria-label={scrollable ? label : undefined}
    tabIndex={scrollable ? 0 : undefined} sx={{ minWidth: 0, overflowY: 'auto', scrollMarginTop: 'calc(var(--page-title-height, 0px) + 16px)' }}>
    {children}
  </Box>;
}

export function OperationFeedback({ actions }: { actions: PersonnelActions }) {
  const { t } = useTranslation(['personnel', 'common']);
  const label = usePersonnelLabel();
  const content = useRef<HTMLDivElement>(null);
  const receiptTitle = useId();
  useEffect(() => { if (actions.error !== undefined || actions.receipt) content.current?.focus(); }, [actions.error, actions.receipt]);
  if (actions.error === undefined && !actions.receipt && !actions.busy && !actions.uncertain) return null;
  return <Stack ref={content} spacing={1} tabIndex={-1} sx={{ minWidth: 0, outline: 'none', scrollMarginTop: 'calc(var(--page-title-height, 0px) + 16px)' }}>
    {actions.error !== undefined && (actions.error instanceof PersonnelInputError
      ? <Alert severity="warning">{t(actions.error.messageKey)}</Alert> : <Failure error={actions.error} />)}
    {actions.error instanceof ApiError && <PreviewWarnings warnings={actions.error.warnings} />}
    {actions.uncertain && <Alert severity="warning">
      {t('operation.uncertain')}
      <Box sx={{ mt: 1 }}><Button color="inherit" variant="outlined" onClick={actions.retry}>{t('operation.retry')}</Button></Box>
    </Alert>}
    {actions.receipt && <Alert role="status" severity="success" aria-labelledby={receiptTitle} onClose={actions.clearReceipt}>
      <Typography id={receiptTitle}>{t('operation.saved', { state: label(actions.receipt.state) })}</Typography>
      <CopyValue value={actions.receipt.id} label={t('operation.copy')} />
    </Alert>}
    {actions.busy && <Typography role="status" variant="body2" color="text.secondary">{t('common:feedback.processing')}</Typography>}
  </Stack>;
}

export function SectionTitle({ children }: { children: ReactNode }) {
  return <Typography component="h3" variant="subtitle1" sx={{ fontWeight: 600 }}>{children}</Typography>;
}
