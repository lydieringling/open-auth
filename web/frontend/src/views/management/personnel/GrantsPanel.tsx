import { useEffect, useState, type FormEvent } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import Divider from '@mui/material/Divider';
import FormControlLabel from '@mui/material/FormControlLabel';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import type { Organization } from '../../../api/management';
import CopyValue from '../../../components/common/CopyValue';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import Section from '../../../components/common/Section';
import Field from '../../../components/forms/Field';
import SerializedDateTimeField from '../../../components/forms/SerializedDateTimeField';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import type { PersonnelGrant, PersonnelScope } from '../../../hooks/usePersonnelWorkspace';
import { useSession } from '../../../router/session';
import { isRecordId } from '../../../router/workspaceContext';
import { compareInstants } from '../../../time/calendar';
import { PersonnelInputError, usePersonnelPage, usePersonnelQuery, useScopeError } from './api';
import { formText, personnelRights, usePersonnelLabel, type PersonRecord } from './model';
import { DefinitionRows, InstantInterval, PersonnelList, PersonnelStatus } from './Presentation';
import type { GrantsPage, PersonnelPanelProps } from './panel';

const organizationRights = ['position', 'history', 'audit', 'export'];
const manualOrg = '__manual';

function organizationPath(organizations: Organization[], id?: string) {
  if (!id) return undefined;
  const names = [];
  const seen = new Set<string>();
  let node = organizations.find(row => row.id === id);
  while (node && !seen.has(node.id)) {
    names.unshift(node.name);
    seen.add(node.id);
    node = organizations.find(row => row.id === node!.parent_id);
  }
  return names.length ? names.join(' / ') : undefined;
}

function childOf(organizations: Organization[], id: string, root: string) {
  let current = organizations.find(row => row.id === id);
  const seen = new Set<string>();
  while (current && !seen.has(current.id)) {
    if (current.id === root || current.parent_id === root) return true;
    seen.add(current.id);
    const parent = current.parent_id;
    current = organizations.find(row => row.id === parent);
  }
  return false;
}

type Adjustment = 'revoke' | 'pause';

function adjustmentFor(row: PersonnelGrant, accountId: string, role: PersonnelPanelProps['role'], grant?: PersonnelGrant): Adjustment | undefined {
  if (row.account_id === accountId) return;
  if (role === 'lead') return row.role !== 'lead' && row.authority_id === grant?.id ? 'revoke' : undefined;
  if (role === 'duty') return row.role === 'lead' ? 'revoke' : 'pause';
}

function adjustmentLabel(adjustment: Adjustment, targetIsLead: boolean) {
  return adjustment === 'pause' ? 'grants.pause' : targetIsLead ? 'grants.dismissLead' : 'grants.revoke';
}

export default function GrantsPanel({ page, ...props }: PersonnelPanelProps & { page: GrantsPage }) {
  const { t } = useTranslation('personnel');
  const { role, scope, grant, openPage } = props;
  const lead = role === 'lead' && grant?.role === 'lead';
  if (!lead && (role !== 'duty' || scope.org_id !== scope.base_id)) {
    return <Alert severity="warning">{t('grants.unavailable')}</Alert>;
  }
  if (page.mode === 'issue') return <Section title={t('grants.details')}>
    <Typography variant="body2" color="text.secondary">{t(lead ? 'grants.descriptionLead' : 'grants.descriptionDuty')}</Typography>
    <GrantForm {...props} />
  </Section>;
  if (page.mode === 'current') return <ActiveGrants {...props} />;
  if (page.mode === 'revoke' || page.mode === 'pause') {
    return <GrantAdjustment key={page.mode + ':' + page.id} {...props} id={page.id} adjustment={page.mode} />;
  }
  return <Section title={t(lead ? 'grants.titleLead' : 'grants.titleDuty')}>
    <Typography variant="body2" color="text.secondary">{t(lead ? 'grants.descriptionLead' : 'grants.descriptionDuty')}</Typography>
    <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap', alignItems: 'center' }}>
      <Button variant="contained" onClick={() => openPage({ tab: 'grants', mode: 'issue' })}>
        {t(lead ? 'grants.issue' : 'grants.appoint')}
      </Button>
      <Button variant="outlined" onClick={() => openPage({ tab: 'grants', mode: 'current' })}>{t('grants.current')}</Button>
    </Stack>
    <GrantHistory {...props} />
  </Section>;
}

function GrantHistory({ scope, refresh, onPermissionLost, organizations }: PersonnelPanelProps) {
  const { t } = useTranslation('personnel');
  const [open, setOpen] = useState(false);
  const query = usePersonnelPage<PersonnelGrant & {
    state: string;
    issuer: string;
    issued_reason?: string;
    transitions?: { version: string; operation_id: string; reason: string }[];
  }>(scope, 'grant_history', {}, open, refresh);
  useScopeError(query.error, onPermissionLost);
  return <>
    <Button aria-expanded={open} sx={{ alignSelf: 'flex-start' }} onClick={() => setOpen(!open)}>{t('lookup.history')}</Button>
    {open && <Stack ref={query.listStart} spacing={2} divider={<Divider />}>
      <Resource query={query}>{({ data }) => data.length ? data.map(row => <Stack key={row.id} spacing={1}>
        <GrantDetails row={row} organizations={organizations} />
        <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>{t('lookup.issuer')} · {row.issuer}</Typography>
        {row.issued_reason && <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
          {t('lookup.issuedReason')} · {row.issued_reason}
        </Typography>}
        {row.transitions?.map(change => <Typography key={change.version} variant="body2" sx={{ overflowWrap: 'anywhere' }}>
          {t('lookup.transitionReason', { version: change.version })} · {change.reason}
        </Typography>)}
      </Stack>) : <Alert severity="info">{t('lookup.empty')}</Alert>}</Resource>
      <CursorControls {...query} />
    </Stack>}
  </>;
}

function ActiveGrants({ scope, refresh, onPermissionLost, role, grant, organizations, openPage }: PersonnelPanelProps) {
  const { t } = useTranslation('personnel');
  const { me } = useSession();
  const query = usePersonnelQuery<PersonnelGrant[]>(scope, 'grants', {}, true, refresh);
  useScopeError(query.error, onPermissionLost);
  return <Section title={t('grants.current')}>
    <Typography variant="body2" color="text.secondary">{t('grants.currentHint')}</Typography>
    <Resource query={query}>{grants => grants.length ? <Stack divider={<Divider flexItem />} spacing={2}>
      {grants.map(row => {
        const adjustment = adjustmentFor(row, me.id, role, grant);
        return <Stack key={row.id} spacing={1}>
          <GrantDetails row={row} organizations={organizations} />
          {adjustment && <Button color="warning" variant="outlined" disabled={query.loading} sx={{ alignSelf: 'flex-start' }}
            onClick={() => openPage({ tab: 'grants', mode: adjustment, id: row.id })}>
            {t(adjustmentLabel(adjustment, row.role === 'lead'))}
          </Button>}
        </Stack>;
      })}
    </Stack> : <Alert severity="info">{t('grants.noGrants')}</Alert>}</Resource>
  </Section>;
}

function AccountSearch({ scope, refresh, select, onPermissionLost }: {
  scope: PersonnelScope; refresh: number; select: (id: string) => void; onPermissionLost: (error: unknown) => void;
}) {
  const { t } = useTranslation('personnel');
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [applied, setApplied] = useState('');
  const query = usePersonnelPage<PersonRecord>(scope, 'people', { search: applied }, open && Boolean(applied), refresh);
  useScopeError(query.error, onPermissionLost);
  return <Stack spacing={1.5}>
    <Button sx={{ alignSelf: 'flex-start' }} variant="outlined" aria-expanded={open}
      onClick={() => setOpen(value => !value)}>{t(open ? 'grants.hideSearch' : 'grants.findAccount')}</Button>
    {open && <Stack spacing={1} sx={{ border: 1, borderColor: 'divider', p: 1.5, borderRadius: 1 }}>
      <Stack component="form" spacing={1} onSubmit={(event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        setApplied(search.trim());
      }}>
        <Field required label={t('people.search')} value={search} onChange={event => setSearch(event.target.value)} />
        <Button type="submit" sx={{ alignSelf: 'flex-start' }}>{t('people.find')}</Button>
      </Stack>
      {applied && <>
        <Resource query={query}>{({ data }) => data.length ? <PersonnelList key={query.pageKey} label={t('grants.findAccount')}>
          <List disablePadding ref={query.listStart}>
            {data.map(person => <ListItem key={person.person_id} disableGutters divider sx={{ gap: 1, alignItems: 'center', flexWrap: 'wrap', py: 1 }}>
              <Box sx={{ flex: '1 1 10rem', minWidth: 0, overflowWrap: 'anywhere' }}>
                <Typography>{person.name}</Typography>
                <Typography variant="caption" color="text.secondary">{person.person_id}</Typography>
              </Box>
              <Button disabled={query.loading} onClick={() => { select(person.person_id); setOpen(false); }}>{t('grants.chooseAccount')}</Button>
            </ListItem>)}
          </List>
        </PersonnelList> : <Typography variant="body2" color="text.secondary">{t('people.none')}</Typography>}</Resource>
        <CursorControls {...query} />
      </>}
    </Stack>}
  </Stack>;
}

function GrantForm({ scope, grant, organizations, refresh, actions, setDirty, onPermissionLost, completePage }: PersonnelPanelProps) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const { me } = useSession();
  const dialogs = useDialogs();
  const lead = grant?.role === 'lead';
  const limit = grant?.scope.org_id;
  const organizationOptions = organizations.filter(row => !limit || row.id === limit || grant?.scope.include_children && childOf(organizations, row.id, limit));
  const scopedOnly = Boolean(limit && !grant?.scope.include_children);
  const [account, setAccount] = useState('');
  const [org, setOrg] = useState(limit ?? '');
  const [manualId, setManualId] = useState('');
  const [role, setRole] = useState(lead ? 'editor' : 'lead');
  const [children, setChildren] = useState(false);
  const [fields, setFields] = useState<string[]>([]);
  const [delegate, setDelegate] = useState<string[]>([]);
  const [starts, setStarts] = useState<string>();
  const targetOrg = org === manualOrg ? manualId.trim() : org;
  const availableFields = (lead ? grant?.scope.delegate ?? [] : [...personnelRights, 'confirm'])
    .filter(field => !org || organizationRights.includes(field));
  const availableDelegate = personnelRights.filter(field => !org || organizationRights.includes(field));
  const allowChildren = Boolean(targetOrg && (!limit || grant?.scope.include_children));
  const markDirty = () => setDirty(true);

  function chooseOrg(id: string) {
    setOrg(id);
    setFields(values => values.filter(value => !id || organizationRights.includes(value)));
    setDelegate(values => values.filter(value => !id || organizationRights.includes(value)));
    if (!id) setChildren(false);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const from = formText(data, 'from') || undefined;
    const until = formText(data, 'until') || undefined;
    const selectedFields = fields.filter(field => availableFields.includes(field));
    const selectedDelegate = lead ? [] : delegate.filter(field => availableDelegate.includes(field as typeof personnelRights[number]));
    function validate() {
      if (!isRecordId(account.trim()) || account.trim().toLowerCase() === me.id) throw new PersonnelInputError('grants.invalidAccount');
      if (targetOrg && !isRecordId(targetOrg) || org === manualOrg && !targetOrg || lead && !selectedFields.length) throw new PersonnelInputError('grants.invalidScope');
      const invalidEnd = until && (Date.parse(until) <= Date.now() || from && compareInstants(from, until) >= 0);
      const exceedsLimit = grant?.until && (!until || compareInstants(until, grant.until) > 0);
      if (invalidEnd || exceedsLimit) throw new PersonnelInputError('grants.invalidLimit');
    }
    try { validate(); } catch (error) {
      await actions.run(async () => { throw error; });
      return;
    }
    if (!await dialogs.confirm(t('grants.confirmText', { account: account.trim(), role: label(role) }), {
      title: t('grants.confirm'), okText: t('grants.confirm'),
    })) return;
    await actions.run(async () => {
      await actions.change('grants', {
        base_id: scope.base_id, authority_id: scope.grant_id, account_id: account.trim(), action: 'issue', role,
        scope: {
          org_id: targetOrg || undefined, include_children: allowChildren && children,
          fields: selectedFields, delegate: selectedDelegate,
        }, reason: formText(data, 'reason'), from, until,
      });
      completePage({ tab: 'grants', mode: 'current' });
    });
  }

  return <Stack spacing={2} sx={{ maxWidth: '48rem' }}>
    <AccountSearch scope={scope} refresh={refresh} onPermissionLost={onPermissionLost} select={id => { setAccount(id); markDirty(); }} />
    <Stack component="form" spacing={2} onChange={markDirty} onSubmit={event => void submit(event)}>
      <Field name="account" label={t('grants.account')} value={account} required helperText={t('grants.accountHelp')}
        onChange={event => setAccount(event.target.value)} />
      {lead && <Field select label={t('grants.role')} name="role" value={role} onChange={event => setRole(event.target.value)}>
        <MenuItem value="editor">{label('editor')}</MenuItem>
        <MenuItem value="reviewer">{label('reviewer')}</MenuItem>
      </Field>}
      <Field select label={t('grants.organization')} value={org} disabled={scopedOnly} helperText={t('grants.orgHelp')}
        onChange={event => chooseOrg(event.target.value)} slotProps={{ select: { displayEmpty: true,
          sx: { '& .MuiSelect-select': { whiteSpace: 'normal', overflowWrap: 'anywhere' } } } }}>
        {!limit && <MenuItem value="">{t('grants.wholeBase')}</MenuItem>}
        {limit && !organizationOptions.some(row => row.id === limit) && <MenuItem value={limit}>{t('grants.scopeFallback', { id: limit })}</MenuItem>}
        {organizationOptions.map(row => <MenuItem key={row.id} value={row.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
          {organizationPath(organizations, row.id) ?? row.name}
        </MenuItem>)}
        {!scopedOnly && <MenuItem value={manualOrg}>{t('grants.manualOrganization')}</MenuItem>}
      </Field>
      {org === manualOrg && <Field label={t('grants.organizationId')} value={manualId} required
        onChange={event => setManualId(event.target.value)} />}
      {targetOrg && <FormControlLabel control={<Checkbox checked={allowChildren && children} disabled={!allowChildren}
        onChange={event => setChildren(event.target.checked)} />} label={t('grants.inherit')} />}
      {lead && !availableFields.length && <Alert severity="info">{t('grants.noneDelegate')}</Alert>}
      <PermissionOptions title={t('grants.fields')} options={availableFields} value={fields} onChange={setFields} />
      {!lead && <PermissionOptions title={t('grants.delegate')} options={availableDelegate} value={delegate} onChange={setDelegate} />}
      <SerializedDateTimeField name="from" label={t('grants.from')} onResolved={setStarts} />
      <Typography variant="caption" color="text.secondary">{t('grants.fromHelp')}</Typography>
      <SerializedDateTimeField name="until" label={t('grants.until')} initial={grant?.until} required={Boolean(grant?.until)} after={starts} future />
      <Typography variant="caption" color="text.secondary">{t('grants.untilHelp')}</Typography>
      <Field required name="reason" multiline minRows={2} label={t('grants.reason')} slotProps={{ htmlInput: { maxLength: 1000 } }} />
      <Button variant="contained" type="submit" disabled={actions.busy || lead && !fields.some(field => availableFields.includes(field))}
        sx={{ alignSelf: 'flex-start' }}>{t('grants.confirm')}</Button>
    </Stack>
  </Stack>;
}

function PermissionOptions({ title, options, value, onChange }: {
  title: string; options: readonly string[]; value: string[]; onChange: (value: string[]) => void;
}) {
  const label = usePersonnelLabel();
  return <Box component="fieldset" sx={{ m: 0, p: 1.5, border: 1, borderColor: 'divider', borderRadius: 1, minWidth: 0 }}>
    <Typography component="legend" variant="subtitle2" sx={{ px: 0.5 }}>{title}</Typography>
    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'minmax(0,1fr)', sm: 'repeat(2,minmax(0,1fr))' }, gap: 0.5 }}>
      {options.map(field => <FormControlLabel key={field} control={<Checkbox checked={value.includes(field)}
        onChange={event => onChange(event.target.checked ? [...value, field] : value.filter(item => item !== field))} />}
        label={label(field)} />)}
    </Box>
  </Box>;
}

function GrantDetails({ row, organizations }: { row: PersonnelGrant & { state?: string }; organizations: Organization[] }) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const scopeLabel = row.scope.org_id ? organizationPath(organizations, row.scope.org_id)
    || t('grants.scopeFallback', { id: row.scope.org_id }) : t('workspace.baseScope');
  return <>
    <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap', alignItems: 'center' }}>
      <Typography component="h3" variant="subtitle1" sx={{ fontWeight: 600 }}>{label(row.role)}</Typography>
      <PersonnelStatus state={row.state ?? 'active'} />
    </Stack>
    <DefinitionRows rows={[
      { label: t('grants.account'), value: <CopyValue value={row.account_id} label={t('operation.copy')} /> },
      { label: t('grants.id'), value: <CopyValue value={row.id} label={t('operation.copy')} /> },
      { label: t('workspace.scope'), value: scopeLabel + (row.scope.include_children ? ' · ' + t('grants.inherit') : '') },
      { label: t('grants.fields'), value: row.scope.fields.map(label).join(' · ') || label('none') },
      ...(row.role === 'lead' ? [{ label: t('grants.delegate'), value: row.scope.delegate?.map(label).join(' · ') || label('none') }] : []),
      { label: t('grants.validity'), value: <InstantInterval from={row.from} until={row.until} /> },
    ]} />
  </>;
}

function GrantAdjustment({ id, adjustment, scope, refresh, role, grant, organizations, actions, setDirty, onPermissionLost, completePage }:
  PersonnelPanelProps & { id: string; adjustment: Adjustment }) {
  const { t } = useTranslation('personnel');
  const { me } = useSession();
  const dialogs = useDialogs();
  const [reason, setReason] = useState('');
  // Resolve a fresh, active authorization when entering this page. Use its
  // version for the mutation so a stale page cannot revoke a different grant.
  const query = usePersonnelQuery<PersonnelGrant[]>(scope, 'grants', {}, true, refresh);
  useScopeError(query.error, onPermissionLost);
  const row = query.data?.find(item => item.id === id.toLowerCase() && item.base_id === scope.base_id &&
    adjustmentFor(item, me.id, role, grant) === adjustment);

  useEffect(() => {
    if (query.data && !row) {
      setReason('');
      setDirty(false);
    }
  }, [query.data, row, setDirty]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!row || query.loading || query.error || actions.busy || !reason.trim()) return;
    const action = t(adjustmentLabel(adjustment, row.role === 'lead'));
    if (!await dialogs.confirm(t(adjustment === 'pause' ? 'grants.pauseText' : 'grants.revokeText', { account: row.account_id }),
      { title: action, okText: action, severity: 'warning' })) return;
    if (row.until && Date.parse(row.until) <= Date.now()) {
      query.reload();
      return;
    }
    await actions.run(async () => {
      await actions.change('grants', { ...row, action: adjustment, authority_id: scope.grant_id, base_id: scope.base_id, reason: reason.trim() });
      completePage({ tab: 'grants', mode: 'current' });
    });
  }

  return <Section title={t('grants.details')}>
    <Resource query={query} loadingShape="fields">{() => row ? <>
      <GrantDetails row={row} organizations={organizations} />
      <Alert severity="warning">{t(adjustment === 'pause' ? 'grants.pauseText' : 'grants.revokeText', { account: row.account_id })}</Alert>
      <Stack component="form" spacing={1.5} sx={{ maxWidth: '44rem' }} onSubmit={event => void submit(event)}>
        <Field required label={t('grants.adjust')} value={reason} onChange={event => { setReason(event.target.value); setDirty(true); }}
          slotProps={{ htmlInput: { maxLength: 1000 } }} />
        <Button type="submit" variant="contained" color="warning" disabled={query.loading || actions.busy || !reason.trim()}
          sx={{ alignSelf: 'flex-start' }}>{t(adjustmentLabel(adjustment, row.role === 'lead'))}</Button>
      </Stack>
    </> : <Alert severity="warning">{t('grants.unavailable')}</Alert>}</Resource>
  </Section>;
}
