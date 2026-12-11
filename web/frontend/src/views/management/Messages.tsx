import { useAccountTime } from '../../time/useAccountTime';
import { useEffect, useRef, useState } from 'react';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link, useParams, useSearchParams } from 'react-router';
import { write } from '../../api/client';
import { memberAuditPath, messageEndpoint, messagePath, messageReadEvent, type Message } from '../../api/messages';
import CursorControls from '../../components/common/CursorControls';
import { Failure, Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import RecordPage, { RecordFields } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useResource } from '../../hooks/useResource';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useMessageLabel } from '../../i18n/useMessageLabel';
import { orgPath } from '../../router/workspaceContext';
import { MemberChanges } from './MemberAudit';

export default function Messages({ embedded = false }: { embedded?: boolean }) {
  const { messageId } = useParams();
  const [params] = useSearchParams();
  const id = embedded ? params.get('message') : messageId;
  return id ? <MessageDetail key={id} id={id.toLowerCase()} embedded={embedded} /> : <MessageList embedded={embedded} />;
}

function MessageList({ embedded }: { embedded: boolean }) {
  const { format } = useAccountTime();
  const { t } = useTranslation(['management', 'navigation']);
  const titleFor = useMessageLabel();
  const endpoint = messageEndpoint(embedded);
  const [unread, setUnread] = useState(false);
  const page = useCursorPage<Message>(unread ? endpoint + '?unread=true' : endpoint);
  const title = t('navigation:pages.messages');
  const content = <Stack spacing={1}>
      <Button aria-pressed={unread} onClick={() => setUnread(!unread)} sx={{ alignSelf: 'flex-end' }}>{t('messages.unreadOnly')}</Button>
      <Resource query={page}>{({ data }) => data.length ? <List disablePadding>
        {data.map((message) => <ListItem key={message.id} disablePadding divider>
          <ListItemButton component={Link} to={messagePath(embedded, message.id)} sx={{ gap: 1 }}>
            <ListItemText primary={titleFor(message)}
              secondary={format(message.created_at)}
              slotProps={{ primary: { sx: { fontWeight: message.read_at ? 400 : 700, overflowWrap: 'anywhere' } } }} />
            {!message.read_at && <Typography variant="caption" color="primary.main" sx={{ flexShrink: 0 }}>{t('messages.unread')}</Typography>}
          </ListItemButton>
        </ListItem>)}
      </List> : <Typography color="text.secondary">{t('messages.empty')}</Typography>}</Resource>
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
  const endpoint = messageEndpoint(embedded) + '/' + encodeURIComponent(id);
  const query = useResource<Message>(endpoint);
  const [saved, setSaved] = useState<Message>();
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const active = useRef<AbortController | null>(null);
  const message = query.data && (saved ?? query.data);
  const title = message ? titleFor(message) : t('messages.detail');
  useEffect(() => () => active.current?.abort(), []);

  async function markRead() {
    if (active.current) return;
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setError(undefined);
    try {
      const result = await write<Message>('POST', endpoint + '/read', {}, crypto.randomUUID(), request.signal);
      if (!request.signal.aborted) setSaved(result);
      window.dispatchEvent(new Event(messageReadEvent));
    } catch (failure) {
      if (!request.signal.aborted) { setError(failure); query.reload(); }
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
          { label: t('fields.state'), value: current.read_at ? t('messages.read') : t('messages.unread') },
          ...(row.side ? [{ label: t('approvals.columns.side'), value: label(row.side) }] : []),
          ...(row.result_state ? [{ label: t('approvals.columns.outcome'), value: label(row.result_state) }] : []),
        ]} />
        {row.changes && <MemberChanges changes={row.changes} />}
        <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
          {row.kind !== 'member_change' && <Button component={Link} to={request} variant="contained">{t('messages.openRequest')}</Button>}
          {row.activity_id && <Button component={Link} to={memberAuditPath(row.activity_id)}
            variant={row.kind === 'member_change' ? 'contained' : 'outlined'}>{t('messages.openActivity')}</Button>}
          {!current.read_at && <Button disabled={busy} onClick={() => void markRead()}>{t('messages.markRead')}</Button>}
        </Stack>
      </>;
    }}</Resource>
  </>;
  const parent = { title: t('navigation:pages.messages'), path: messagePath(embedded) };
  return embedded ? <Section title={title} action={<Button component={Link} to={parent.path}>{t('messages.viewAll')}</Button>}>{content}</Section>
    : <RecordPage title={title} parent={parent} onRefresh={query.reload}>{content}</RecordPage>;
}
