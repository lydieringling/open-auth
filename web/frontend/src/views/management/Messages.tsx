import { useAccountTime } from '../../time/useAccountTime';
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useParams, useSearchParams } from 'react-router';
import { ApiError, write } from '../../api/client';
import { memberAuditPath, messageEndpoint, messagePath, messageReadEvent, type Message } from '../../api/messages';
import CursorControls from '../../components/common/CursorControls';
import { Failure, Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import RecordPage, { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useResource } from '../../hooks/useResource';
import { hasPersonnelRole, personnelPath, usePersonnelWorkspace } from '../../hooks/usePersonnelWorkspace';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useMessageLabel } from '../../i18n/useMessageLabel';
import { orgPath } from '../../router/workspaceContext';
import { MemberChanges } from './MemberAudit';

const kinds = ['approval', 'invitation', 'result', 'member_change', 'personnel'] as const;
type MessageKindFilter = Message['kind'] | '';
type MessageFilter = { kind: MessageKindFilter; unread: boolean };

function messageKind(value: unknown): MessageKindFilter {
  return kinds.find((kind) => kind === value) ?? '';
}

function filterParams({ kind, unread }: MessageFilter) {
  return new URLSearchParams({ ...(kind && { kind }), ...(unread && { unread: 'true' }) });
}

function listPath(embedded: boolean, filter: MessageFilter) {
  const route = messagePath(embedded);
  const params = filterParams(filter);
  return params.size ? route + (embedded ? '&' : '?') + params : route;
}

export default function Messages({ embedded = false }: { embedded?: boolean }) {
  const { messageId } = useParams();
  const [params] = useSearchParams();
  const id = embedded ? params.get('message') : messageId;
  return id ? <MessageDetail key={id} id={id.toLowerCase()} embedded={embedded} /> : <MessageList embedded={embedded} />;
}

function MessageList({ embedded }: { embedded: boolean }) {
  const { format, zone } = useAccountTime();
  const { i18n, t } = useTranslation(['management', 'navigation']);
  const dates = useMemo(() => new Intl.DateTimeFormat(i18n.resolvedLanguage ?? i18n.language, {
    dateStyle: 'full', timeZone: zone,
  }), [i18n.resolvedLanguage, i18n.language, zone]);
  const titleFor = useMessageLabel();
  const endpoint = messageEndpoint(embedded);
  const [search, setSearch] = useSearchParams();
  const filter: MessageFilter = { kind: embedded ? '' : messageKind(search.get('kind')), unread: search.get('unread') === 'true' };
  const params = filterParams(filter);
  const page = useCursorPage<Message>(params.size ? endpoint + '?' + params : endpoint);
  const title = t('navigation:pages.messages');
  const reload = useEffectEvent(page.reload);
  useEffect(() => {
    const refresh = () => reload();
    window.addEventListener(messageReadEvent, refresh);
    return () => window.removeEventListener(messageReadEvent, refresh);
  }, []);

  function select(next: MessageFilter) {
    const values = filterParams(next);
    if (embedded) values.set('section', 'messages');
    setSearch(values, { replace: true });
  }

  const hasFilters = Boolean(filter.kind || filter.unread);
  const clear = () => select({ kind: '', unread: false });
  const invalid = page.error instanceof ApiError && page.error.status === 400;
  const content = <Stack spacing={1}>
      <Stack direction="row" useFlexGap sx={{ alignItems: 'end', flexWrap: 'wrap', gap: 1.5 }}>
        {!embedded && <Field name="message-kind" label={t('messages.kindFilter')} select value={filter.kind} size="small"
          onChange={(event) => select({ ...filter, kind: messageKind(event.target.value) })} sx={{ maxWidth: { xs: '100%', sm: '14rem' } }}
          slotProps={{ select: { displayEmpty: true } }}>
          {option('', t('messages.allKinds'))}{kinds.map((kind) => option(kind, t(`messages.kinds.${kind}`)))}
        </Field>}
        <Button size="small" aria-pressed={filter.unread} variant={filter.unread ? 'contained' : 'outlined'}
          onClick={() => select({ ...filter, unread: !filter.unread })}>{t('messages.unreadOnly')}</Button>
        {hasFilters && <Button size="small" onClick={clear}>{t('messages.clearFilters')}</Button>}
      </Stack>
      {invalid && page.first ? <Alert severity="warning" action={<Button color="inherit" onClick={page.first}>{t('organizationSource.rosterFirstPage')}</Button>}>
        {t('workspace.cursorExpired')}
      </Alert> : invalid && filter.kind ? <Alert severity="warning" action={<Button color="inherit" onClick={clear}>{t('messages.clearFilters')}</Button>}>
        {t('messages.kindUnavailable')}
      </Alert> : <Resource query={page}>{({ data }) => {
        const groups = new Map<string, Message[]>();
        for (const row of data) {
          const date = dates.format(new Date(row.created_at));
          const group = groups.get(date);
          if (group) group.push(row);
          else groups.set(date, [row]);
        }
        if (!groups.size) return <Alert severity="info">{t(hasFilters ? 'messages.filteredEmpty' : 'messages.empty')}</Alert>;
        return <Stack ref={page.listStart} spacing={2}>
          <Typography variant="body2" color="text.secondary" role="status">{t('messages.pageCount', { count: data.length })}</Typography>
          {[...groups].map(([day, messages]) => <Box key={day} component="section" aria-label={day}>
            <Typography variant="subtitle2" component="h2">{day}</Typography>
            <List disablePadding>
              {messages.map((message) => <ListItem key={message.id} disablePadding divider>
                <ListItemButton component={Link} to={messagePath(embedded, message.id)} state={{ messageFilter: filter }} sx={{ gap: 1 }}>
                  <ListItemText primary={titleFor(message)} secondary={format(message.created_at)}
                    slotProps={{ primary: { sx: { fontWeight: message.read_at ? 400 : 700, overflowWrap: 'anywhere' } } }} />
                  {!message.read_at && <Typography variant="caption" color="primary.main" sx={{ flexShrink: 0 }}>{t('messages.unread')}</Typography>}
                </ListItemButton>
              </ListItem>)}
            </List>
          </Box>)}
        </Stack>;
      }}</Resource>}
      <CursorControls {...page} />
    </Stack>;
  return embedded ? <Section title={title}>{content}</Section> : <PageContainer
    title={title} breadcrumbs={[{ title: t('navigation:pages.account'), path: '/account' }, { title }]} onRefresh={page.reload}>
    {content}
  </PageContainer>;
}

function MessageDetail({ id, embedded }: { id: string; embedded: boolean }) {
  const { format } = useAccountTime();
  const { t } = useTranslation(['management', 'navigation']);
  const label = useDomainLabel();
  const titleFor = useMessageLabel();
  const personnel = usePersonnelWorkspace();
  const { state } = useLocation();
  const endpoint = messageEndpoint(embedded) + '/' + encodeURIComponent(id);
  const query = useResource<Message>(endpoint);
  const [saved, setSaved] = useState<Message>();
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const active = useRef<AbortController | null>(null);
  const key = useRef<string | null>(null);
  const readStatus = useRef<HTMLSpanElement>(null);
  const message = query.data && (saved ?? query.data);
  const title = message ? titleFor(message) : t('messages.detail');
  useEffect(() => () => active.current?.abort(), []);
  useEffect(() => { if (saved?.read_at) readStatus.current?.focus({ preventScroll: true }); }, [saved]);

  async function markRead() {
    if (active.current) return;
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setError(undefined);
    try {
      const result = await write<Message>('POST', endpoint + '/read', {}, key.current ??= crypto.randomUUID(), request.signal);
      if (!request.signal.aborted) setSaved(result);
      window.dispatchEvent(new Event(messageReadEvent));
    } catch (failure) {
      if (!request.signal.aborted) {
        setError(failure);
        query.reload();
        window.dispatchEvent(new Event(messageReadEvent));
      }
    } finally {
      if (!request.signal.aborted) setBusy(false);
      active.current = null;
    }
  }

  const content = <>
    {error !== undefined && <Failure error={error} />}
    <Resource query={query} loadingShape="fields">{(row) => {
      const current = message ?? row;
      const root = row.side === 'system' ? '/system' : orgPath(row.step_org_id);
      const request = row.kind === 'approval' ? root + '/approvals/' + row.request_id + '/' + row.side : '/account/requests/' + row.request_id;
      return <>
        <RecordFields fields={[
          { label: t('messages.receivedAt'), value: format(row.created_at) },
          { label: t('fields.state'), value: <Box component="span" ref={readStatus} tabIndex={-1} role="status">
            {t(current.read_at ? 'messages.read' : 'messages.unread')}
          </Box> },
          ...(row.side ? [{ label: t('approvals.columns.side'), value: label(row.side) }] : []),
          ...(row.result_state ? [{ label: t('approvals.columns.outcome'), value: label(row.result_state) }] : []),
        ]} />
        {row.changes && <MemberChanges changes={row.changes} />}
        <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
          {row.kind === 'personnel' && hasPersonnelRole(personnel.data) && row.changes?.some((change) =>
            ['personnel_task', 'personnel_result_vacancy', 'personnel_vacancy', 'personnel_lead_vacancy', 'personnel_grant', 'personnel_submit', 'personnel_result'].includes(change.action)) &&
            <Button component={Link} to={personnelPath} variant="outlined">{t('navigation:pages.personnel')}</Button>}
          {row.kind !== 'member_change' && row.kind !== 'personnel' && <Button component={Link} to={request} variant="contained">{t('messages.openRequest')}</Button>}
          {row.activity_id && <Button component={Link} to={memberAuditPath(row.activity_id)}
            variant={row.kind === 'member_change' ? 'contained' : 'outlined'}>{t('messages.openActivity')}</Button>}
          {!current.read_at && <Button disabled={busy} onClick={() => void markRead()}>{t('messages.markRead')}</Button>}
        </Stack>
      </>;
    }}</Resource>
  </>;
  const parent = { title: t('navigation:pages.messages'), path: listPath(embedded, {
    kind: embedded ? '' : messageKind(state?.messageFilter?.kind), unread: state?.messageFilter?.unread === true,
  }) };
  return embedded ? <Section title={title} action={<Button component={Link} to={parent.path}>{t('messages.viewAll')}</Button>}>{content}</Section>
    : <RecordPage title={title} parent={parent} onRefresh={query.reload}>{content}</RecordPage>;
}
