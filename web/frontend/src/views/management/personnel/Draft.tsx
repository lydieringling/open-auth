import { useState, type FormEvent } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import Divider from '@mui/material/Divider';
import FormControlLabel from '@mui/material/FormControlLabel';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { post } from '../../../api/client';
import { Resource } from '../../../components/common/Feedback';
import DateTimeField from '../../../components/forms/DateTimeField';
import Field from '../../../components/forms/Field';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import type { PersonnelGrant, PersonnelScope } from '../../../hooks/usePersonnelWorkspace';
import { compareInstants, type LocalTime } from '../../../time/calendar';
import { useAccountTime } from '../../../time/useAccountTime';
import { PersonnelInputError, usePersonnelQuery, useScopeError, type PersonnelActions } from './api';
import { OtherDraftFiles, StagedFiles, type StagedMaterial } from './Files';
import { factKinds, formText, shiftDay, usePersonnelLabel, type Candidate, type Fact, type FactKind, type Impact, type PersonRecord, type Position, type Proposal } from './model';
import { CalendarInterval, FactList, ImpactPanel, Instant, SectionTitle, TimeNotes, initialInstant, readInstant } from './Presentation';

interface DraftProps {
  person: PersonRecord;
  scope: PersonnelScope;
  fields: string[];
  grant?: PersonnelGrant;
  refresh: number;
  disabled: boolean;
  actions: PersonnelActions;
  setDirty: (value: boolean) => void;
  onPermissionLost: (error: unknown) => void;
  onSubmitted: (id: string) => void;
}

export default function Draft({ person, scope, fields, grant, refresh, disabled, actions, setDirty, onPermissionLost, onSubmitted }: DraftProps) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const { zone } = useAccountTime();
  const [changes, setChanges] = useState<Fact[]>([]);
  const [requestId] = useState(() => crypto.randomUUID());
  const [staged, setStaged] = useState<StagedMaterial[]>([]);
  const [effective, setEffective] = useState<LocalTime>({ value: '' });
  const [preview, setPreview] = useState<{ impact: Impact; payload: Proposal & PersonnelScope & { preview: string } }>();
  const [candidate, setCandidate] = useState('');
  const [exclude, setExclude] = useState('');
  const positionQuery = usePersonnelQuery<Position[]>(scope, 'positions', {}, fields.includes('position'), refresh);
  const candidateQuery = usePersonnelQuery<Candidate[]>(scope, 'candidates', { person_id: person.person_id },
    Boolean(grant?.role === 'editor' && !grant.scope.org_id), refresh);
  useScopeError(positionQuery.error, onPermissionLost);
  useScopeError(candidateQuery.error, onPermissionLost);
  const candidates = candidateQuery.data ?? [];
  const canFiles = fields.includes('files') && !grant?.scope.org_id && !scope.duty_id;
  const base = { ...scope, person_id: person.person_id, expected_version: person.version, request_id: requestId };
  const linked = candidates.filter(item => changes.some(fact => fact.kind === item.kind));
  const excluded = !changes.length && !staged.length ? candidates.find(item => item.id === exclude) : undefined;
  const facts = [...(person.facts ?? []).filter(fact => !changes.some(change => change.id === fact.id)), ...changes];
  const choices = factKinds.filter(kind => fields.includes(kind));

  function edit() {
    setPreview(undefined);
    setDirty(true);
  }

  function addChange(fact: Fact) {
    if (fact.void && staged.some(file => file.objectId === fact.id)) throw new PersonnelInputError('files.removeFirst');
    setChanges(items => [...items.filter(item => item.id !== fact.id), fact]);
    setExclude('');
    edit();
  }

  function removeChange(fact: Fact) {
    void actions.run(async () => {
      if (staged.some(file => file.objectId === fact.id)) throw new PersonnelInputError('files.removeFirst');
      setChanges(items => items.filter(item => item.id !== fact.id));
      edit();
    });
  }

  function previewChange(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    setPreview(undefined);
    void actions.run(async () => {
      if (!changes.length && !excluded) throw new PersonnelInputError('draft.incomplete');
      const ordered = [...changes].sort((a, b) => Number(b.kind === 'employment') - Number(a.kind === 'employment'));
      const payload = {
        ...base,
        changes: excluded ? [{ id: requestId, kind: excluded.kind, from: '' }] : ordered,
        exclude: Boolean(excluded),
        files: staged.map(file => file.id),
        candidate_id: excluded?.id ?? linked.find(item => item.id === candidate)?.id,
        reason: formText(data, 'reason'),
        basis: formText(data, 'basis'),
        effective_at: readInstant(effective, zone) ?? new Date().toISOString(),
      };
      if (!payload.reason || !payload.basis) throw new PersonnelInputError('draft.incomplete');
      const impact = await post<Impact>('/personnel/preview', payload);
      setPreview({ impact, payload: { ...payload, preview: impact.preview } });
    });
  }

  function submit() {
    if (!preview || disabled) return;
    void actions.run(async () => {
      const result = await actions.change('submit', preview.payload);
      setDirty(false);
      onSubmitted(result.id);
    });
  }

  return <Stack spacing={2.5} inert={disabled}>
    <Typography variant="body2" color="text.secondary">{t('draft.intro')}</Typography>
    <TimeNotes />
    <Stack sx={{ maxWidth: '44rem' }} spacing={2}>
      <SectionTitle>{t('draft.factSection')}</SectionTitle>
      {fields.includes('position') && <Resource query={positionQuery} loadingShape="text">{positions =>
        !positions.length && <Typography variant="body2" color="text.secondary">{t('people.noPositions')}</Typography>}</Resource>}
      {scope.duty_id && <Alert severity="info">{t('draft.positionEndOnly')}</Alert>}
      {choices.length > 0 && <FactEditor person={person} facts={facts} changes={changes} choices={choices}
        positions={positionQuery.data ?? []} duty={Boolean(scope.duty_id)} actions={actions} onAdd={addChange} markDirty={edit} />}
    </Stack>
    <Divider />
    <Stack spacing={1.5}>
      <SectionTitle>{t('draft.changeSection')}</SectionTitle>
      {changes.length ? <FactList facts={changes} actions={fact => <Button size="small" color="error"
        aria-label={t('draft.remove') + ' · ' + label(fact.kind)} onClick={() => removeChange(fact)}>{t('draft.remove')}</Button>} />
        : <Typography variant="body2" color="text.secondary">{t('draft.noChanges')}</Typography>}
    </Stack>
    {canFiles && <>
      <Divider />
      <Box sx={{ maxWidth: '44rem' }}>
        <StagedFiles base={base} changes={changes} staged={staged} actions={actions} markDirty={edit}
          onChange={files => { setStaged(files); setExclude(''); edit(); }} />
        <OtherDraftFiles scope={scope} person={person.person_id} request={requestId} actions={actions}
          onPermissionLost={onPermissionLost} />
      </Box>
    </>}
    <Divider />
    <Stack component="form" spacing={2} onSubmit={previewChange} onChange={edit} sx={{ maxWidth: '44rem' }}>
      <SectionTitle>{t('draft.evidenceSection')}</SectionTitle>
      {grant?.role === 'editor' && !grant.scope.org_id && <Resource query={candidateQuery}>{items => items.length > 0
        ? <Typography variant="body2" color="text.secondary">{t('draft.candidateHint')}</Typography> : null}</Resource>}
      {linked.length > 0 && <Field name="candidate" select label={t('draft.candidate')} value={linked.some(row => row.id === candidate) ? candidate : ''}
        onChange={event => setCandidate(event.target.value)} slotProps={{ select: { displayEmpty: true } }}>
        <MenuItem value="">{t('draft.notLinked')}</MenuItem>
        {linked.map(item => <MenuItem key={item.id} value={item.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
          {label(item.kind)} · {item.evidence.value || item.evidence.assigned_name || item.id.slice(-8)} · {label(item.state)}
        </MenuItem>)}
      </Field>}
      {candidates.length > 0 && !changes.length && !staged.length && <Field name="exclude" select label={t('draft.exclude')}
        value={exclude} onChange={event => setExclude(event.target.value)} slotProps={{ select: { displayEmpty: true } }}>
        <MenuItem value="">{t('draft.notExcluded')}</MenuItem>
        {candidates.map(item => <MenuItem key={item.id} value={item.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
          {label(item.kind)} · {item.evidence.value || item.evidence.assigned_name || item.id.slice(-8)}
        </MenuItem>)}
      </Field>}
      <DateTimeField name="effective" label={t('draft.effective')} seconds input={effective} onChange={setEffective} />
      {!effective.value && <Typography variant="caption" color="text.secondary">{t('draft.immediate')}</Typography>}
      <Field required name="basis" label={t('draft.basis')} slotProps={{ htmlInput: { maxLength: 1000 } }} />
      <Field required multiline minRows={2} name="reason" label={t('draft.reason')} slotProps={{ htmlInput: { maxLength: 1000 } }} />
      {!changes.length && !excluded && <Typography variant="body2" color="text.secondary">{t('draft.needMatter')}</Typography>}
      <Button type="submit" disabled={disabled || (!changes.length && !excluded)} variant="outlined" sx={{ alignSelf: 'flex-start' }}>
        {t(preview ? 'draft.retryPreview' : 'draft.preview')}
      </Button>
    </Stack>
    {preview && <Stack spacing={2}>
      <Divider />
      <SectionTitle>{t('draft.previewTitle')}</SectionTitle>
      <Typography variant="body2" color="text.secondary">{t('requests.effective')} · <Instant value={preview.payload.effective_at} /></Typography>
      <ImpactPanel {...preview.impact} submitting />
      <Alert severity="info">{t('draft.approvalHint')}</Alert>
      <Box sx={{ position: 'sticky', bottom: 0, bgcolor: 'background.paper', pt: 1, pb: 1, zIndex: 1 }}>
        <Button variant="contained" disabled={disabled || actions.busy} onClick={submit}>{t('draft.submit')}</Button>
      </Box>
    </Stack>}
  </Stack>;
}

function FactEditor({ person, facts, changes, choices, positions, duty, actions, onAdd, markDirty }: {
  person: PersonRecord;
  facts: Fact[];
  changes: Fact[];
  choices: readonly FactKind[];
  positions: Position[];
  duty: boolean;
  actions: PersonnelActions;
  onAdd: (fact: Fact) => void;
  markDirty: () => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const { format } = useAccountTime();
  const dialogs = useDialogs();
  const [kind, setKind] = useState<FactKind>(choices[0]);
  const [existing, setExisting] = useState('');
  const [entryDirty, setEntryDirty] = useState(false);
  const records = facts.filter(fact => fact.kind === kind && !fact.void &&
    (!duty || changes.some(change => change.id === fact.id) || !fact.until && person.relations?.some(relation => relation.membership_id === fact.membership_id)));
  const current = records.find(fact => fact.id === existing);
  const original = person.facts?.find(fact => fact.id === current?.id);

  async function select(nextKind: FactKind, nextRecord: string) {
    if (entryDirty && !await dialogs.confirm(t('workspace.leaveDraft'), {
      title: t('workspace.leaveTitle'), okText: t('workspace.discard'), severity: 'warning',
    })) return;
    setKind(nextKind);
    setExisting(nextRecord);
    setEntryDirty(false);
  }

  return <Stack spacing={2}>
    <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'repeat(2,minmax(0,1fr))' } }}>
      <Field select label={t('draft.matter')} value={kind} onChange={event => void select(event.target.value as FactKind, '')}>
        {choices.map(kind => <MenuItem key={kind} value={kind}>{label(kind)}</MenuItem>)}
      </Field>
      <Field select label={t('draft.record')} value={current?.id ?? ''} onChange={event => void select(kind, event.target.value)}
        slotProps={{ select: { displayEmpty: true, sx: { '& .MuiSelect-select': { whiteSpace: 'normal', overflowWrap: 'anywhere' } } } }}>
        <MenuItem value="">{t('draft.new')}</MenuItem>
        {records.map(fact => <MenuItem key={fact.id} value={fact.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
          {fact.kind === 'position' ? format(fact.from) : fact.from} · {fact.position_none ? t('facts.positionNone') : fact.value || fact.contract?.number || label(fact.kind)}
          {changes.some(change => change.id === fact.id) && ' · ' + t('draft.added')}
        </MenuItem>)}
      </Field>
    </Box>
    <FactForm key={kind + ':' + (current?.id ?? '')} kind={kind} current={current} original={original} duty={duty}
      person={person} facts={facts} positions={positions} actions={actions}
      onAdd={fact => {
        onAdd(fact);
        setExisting(fact.id);
        setEntryDirty(false);
      }}
      markDirty={() => { setEntryDirty(true); markDirty(); }} />
  </Stack>;
}

function DateField({ name, label, value, required = false, last = false }: {
  name: string; label: string; value?: string; required?: boolean; last?: boolean;
}) {
  return <Field name={name} type="date" label={label} required={required} defaultValue={value ?? ''}
    slotProps={{ htmlInput: { min: '1000-01-01', max: last ? '9999-12-30' : '9999-12-31' } }} />;
}

function FactForm({ kind, current, original, person, facts, positions, duty, actions, onAdd, markDirty }: {
  kind: FactKind;
  current?: Fact;
  original?: Fact;
  person: PersonRecord;
  facts: Fact[];
  positions: Position[];
  duty: boolean;
  actions: PersonnelActions;
  onAdd: (fact: Fact) => void;
  markDirty: () => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const { zone, format } = useAccountTime();
  const stages = facts.filter(fact => fact.kind === 'employment' && !fact.void).sort((a, b) => b.from.localeCompare(a.from));
  const [stageId, setStageId] = useState(current?.employment_id ?? (stages.length === 1 ? stages[0].id : ''));
  const stage = stages.find(fact => fact.id === stageId);
  const [startAt, setStartAt] = useState<LocalTime>(() => initialInstant(kind === 'position' ? current?.from : undefined, zone));
  const [endAt, setEndAt] = useState<LocalTime>(() => initialInstant(kind === 'position' ? current?.until : undefined, zone));
  const [relationId, setRelationId] = useState(current?.membership_id ?? '');
  const [positionId, setPositionId] = useState(current?.position_none ? 'none' : current?.position_id ?? '');
  const [atStart, setAtStart] = useState(!current);
  const [voided, setVoided] = useState(false);
  const [signTerm, setSignTerm] = useState(current?.contract?.contract_period.kind ?? '');
  const [trial, setTrial] = useState(current?.contract?.probation_period.kind ?? '');
  const endOnly = duty && Boolean(original) && kind === 'position';
  const relation = person.relations?.find(row => row.membership_id === relationId);
  const position = positions.find(item => item.id === positionId);
  const existingPosition = current?.position_id === positionId ? current : undefined;
  const currentContract = current?.contract;
  const noPosition = positionId === 'none';

  function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void actions.run(async () => {
      if (voided && original) {
        onAdd({ ...original, void: true });
        return;
      }
      const fact: Fact = {
        kind, id: current?.id ?? crypto.randomUUID(), employment_id: kind !== 'employment' ? stageId || undefined : undefined,
        from: formText(data, 'from'), until: shiftDay(formText(data, 'until'), 1) || undefined,
      };
      if (kind === 'staff' || kind === 'type') fact.value = formText(data, 'value');
      if (kind === 'position') {
        if (endOnly && original) {
          const until = readInstant(endAt, zone, original.until);
          if (!until) throw new PersonnelInputError('draft.invalidTime');
          Object.assign(fact, original, { until });
        } else {
          if ((!relation && !original) || (!noPosition && !position && !existingPosition)) throw new PersonnelInputError('draft.incomplete');
          const from = atStart && relation ? relation.started_at : readInstant(startAt, zone, current?.from);
          if (!from) throw new PersonnelInputError('draft.invalidTime');
          Object.assign(fact, {
            membership_id: original?.membership_id ?? relation?.membership_id,
            org_id: original?.org_id ?? relation?.org_id,
            from, until: readInstant(endAt, zone, current?.until),
          });
          if (noPosition) {
            fact.position_none = true;
          } else {
            Object.assign(fact, {
              position_id: positionId,
              dictionary_version: position?.version ?? existingPosition?.dictionary_version,
              value: position?.name ?? existingPosition?.value,
              position_code: position?.code ?? existingPosition?.position_code,
            });
          }
        }
        if (fact.until && compareInstants(fact.from, fact.until) >= 0) throw new PersonnelInputError('draft.invalidRange');
      } else if (!fact.from || fact.until && fact.until <= fact.from) throw new PersonnelInputError('draft.invalidRange');

      if (kind === 'contract') {
        const signedEnd = signTerm === 'fixed' ? shiftDay(formText(data, 'signedUntil'), 1) : undefined;
        const trialStart = trial === 'fixed' ? formText(data, 'trialFrom') : '';
        const trialEnd = trial === 'fixed' ? shiftDay(formText(data, 'trialUntil'), 1) : undefined;
        if (!signTerm || !trial || signTerm === 'fixed' && (!signedEnd || signedEnd <= fact.from)
          || trial === 'fixed' && (!trialStart || !trialEnd || trialEnd <= trialStart)) throw new PersonnelInputError('draft.invalidRange');
        fact.contract = {
          number: formText(data, 'number'), type: formText(data, 'type'), signed_position: formText(data, 'signed'),
          employment_start: formText(data, 'hire'), previous_id: formText(data, 'previous_id') || undefined,
          contract_period: { kind: signTerm, from: fact.from, until: signedEnd },
          probation_period: trial === 'fixed' ? { kind: trial, from: trialStart, until: trialEnd } : { kind: 'none' },
        };
        fact.until ||= signedEnd;
        if (signedEnd && fact.until && fact.until > signedEnd ||
          trialEnd && (trialStart < fact.from || signedEnd && trialEnd > signedEnd)) throw new PersonnelInputError('draft.invalidRange');
      }
      onAdd(fact);
    });
  }

  return <Stack component="form" spacing={2} onSubmit={add} onChange={markDirty}>
    {original && !duty && <FormControlLabel control={<Checkbox checked={voided} onChange={event => setVoided(event.target.checked)} />}
      label={t('draft.void')} />}
    {!voided && <>
      {kind !== 'employment' && !endOnly && stages.length > 0 && <Field name="employment_id" label={t('draft.stage')} select
        value={stageId} onChange={event => setStageId(event.target.value)} slotProps={{ select: { displayEmpty: true } }}>
        <MenuItem value="">{t('draft.autoStage')}</MenuItem>
        {stages.map(stage => <MenuItem key={stage.id} value={stage.id}><CalendarInterval from={stage.from} until={stage.until} /></MenuItem>)}
      </Field>}
      {kind !== 'position' && <>
        <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'repeat(2,minmax(0,1fr))' } }}>
          <DateField name="from" label={t(kind === 'employment' ? 'draft.hire' : kind === 'contract' ? 'draft.contractFrom' : 'draft.from')}
            value={current?.from || stage?.from} required />
          <DateField name="until" label={t(kind === 'employment' ? 'draft.employmentLast' : kind === 'contract' ? 'draft.contractLast' : 'draft.last')}
            value={shiftDay(current?.until, -1)} last />
        </Box>
      </>}
      {(kind === 'staff' || kind === 'type') && <Field required name="value" label={label(kind)} defaultValue={current?.value}
        helperText={kind === 'staff' ? t('draft.staffHelp') : undefined}
        slotProps={{ htmlInput: kind === 'staff' ? { maxLength: 64, pattern: '[A-Za-z0-9._\\-]{1,64}' } : { maxLength: 160 } }} />}
      {kind === 'position' && <>
        {endOnly ? <Typography variant="body2">{current?.position_none ? t('facts.positionNone') : current?.value} · <Instant value={current?.from} /></Typography> : <>
          {original ? <Typography variant="body2" color="text.secondary">{t('draft.positionRelation')} · {relation?.name || original.org_id}</Typography> : <Field required select
            label={t('draft.positionRelation')} name="relation" value={relationId} onChange={event => setRelationId(event.target.value)}
            slotProps={{ select: { displayEmpty: true } }}>
            <MenuItem value="" disabled>—</MenuItem>
            {person.relations?.map(row => <MenuItem key={row.membership_id} value={row.membership_id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
              {row.name} · {format(row.started_at)}
            </MenuItem>)}
          </Field>}
          <Field required select label={t('draft.position')} name="position" value={positionId}
            slotProps={{ select: { displayEmpty: true } }} onChange={event => setPositionId(event.target.value)}>
            <MenuItem value="" disabled>—</MenuItem>
            <MenuItem value="none">{t('facts.positionNone')}</MenuItem>
            {current?.position_id && !positions.some(item => item.id === current.position_id) &&
              <MenuItem value={current.position_id}>{current.position_code} · {current.value}</MenuItem>}
            {positions.map(item => <MenuItem key={item.id} value={item.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>{item.code} · {item.name}</MenuItem>)}
          </Field>
          {!original && <FormControlLabel control={<Checkbox checked={atStart} onChange={event => setAtStart(event.target.checked)} />}
            label={t('draft.atStart')} />}
          {!atStart && <DateTimeField name="start" label={t('draft.positionStart')} seconds input={startAt} onChange={setStartAt} required />}
          {atStart && relation && <Typography variant="body2" color="text.secondary">{t('draft.positionStart')} · <Instant value={relation.started_at} /></Typography>}
        </>}
        <DateTimeField name="end" label={t('draft.positionEnd')} seconds input={endAt} onChange={setEndAt} required={endOnly} />
      </>}
      {kind === 'contract' && <>
        <Field required name="number" label={t('facts.contractNumber')} defaultValue={currentContract?.number} slotProps={{ htmlInput: { maxLength: 128 } }} />
        <Field required name="type" label={t('facts.contractType')} defaultValue={currentContract?.type} />
        <DateField name="hire" label={t('facts.signedHire')} value={currentContract?.employment_start || stage?.from} required />
        <Field required name="signed" label={t('facts.signedPosition')} defaultValue={currentContract?.signed_position} />
        <Field required select name="period" label={t('draft.signedTerm')} value={signTerm} onChange={event => setSignTerm(event.target.value)}>
          <MenuItem value="indefinite">{label('indefinite')}</MenuItem>
          <MenuItem value="fixed">{label('fixed')}</MenuItem>
        </Field>
        {signTerm === 'fixed' && <DateField name="signedUntil" label={t('draft.signedLast')} value={shiftDay(currentContract?.contract_period.until, -1)} required last />}
        <Field required select name="trial" label={t('draft.trial')} value={trial} onChange={event => setTrial(event.target.value)}>
          <MenuItem value="none">{label('none')}</MenuItem>
          <MenuItem value="fixed">{label('fixed')}</MenuItem>
        </Field>
        {trial === 'fixed' && <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'repeat(2,minmax(0,1fr))' } }}>
          <DateField name="trialFrom" label={t('draft.trialFrom')} value={currentContract?.probation_period.from} required />
          <DateField name="trialUntil" label={t('draft.trialLast')} value={shiftDay(currentContract?.probation_period.until, -1)} required last />
        </Box>}
        <Field select name="previous_id" label={t('draft.previous')} defaultValue={currentContract?.previous_id ?? ''}
          slotProps={{ select: { displayEmpty: true } }}>
          <MenuItem value="">{label('none')}</MenuItem>
          {facts.filter(fact => fact.kind === 'contract' && !fact.void && fact.id !== current?.id).map(fact =>
            <MenuItem key={fact.id} value={fact.id}>{fact.contract?.number} · {fact.from}</MenuItem>)}
        </Field>
      </>}
    </>}
    <Button type="submit" variant="outlined" sx={{ alignSelf: 'flex-start' }}
      disabled={actions.busy || kind === 'position' && !voided && !endOnly && !original && !person.relations?.length}>
      {t('draft.add')}
    </Button>
  </Stack>;
}
