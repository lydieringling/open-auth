import { useEffect, useEffectEvent, useId, useRef, useState } from 'react';
import CloseOutlined from '@mui/icons-material/CloseOutlined';
import NotificationsOutlined from '@mui/icons-material/NotificationsOutlined';
import Badge from '@mui/material/Badge';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import ClickAwayListener from '@mui/material/ClickAwayListener';
import IconButton from '@mui/material/IconButton';
import List from '@mui/material/List';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Paper from '@mui/material/Paper';
import Popper from '@mui/material/Popper';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router';
import { messageEndpoint, messagePath, messageReadEvent, type Message } from '../api/messages';
import type { CursorPage } from '../api/management';
import { Resource } from '../components/common/Feedback';
import { useResource } from '../hooks/useResource';
import { useUnreadMessages } from '../hooks/useUnreadMessages';
import { useMessageLabel } from '../i18n/useMessageLabel';
import { useAccountTime } from '../time/useAccountTime';

export default function MessageButton({ restricted }: { restricted: boolean }) {
  const { t } = useTranslation(['navigation', 'management']);
  const { format } = useAccountTime();
  const titleFor = useMessageLabel();
  const navigate = useNavigate();
  const { key } = useLocation();
  const id = useId();
  const anchor = useRef<HTMLButtonElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const [openAt, setOpenAt] = useState<string>();
  const open = openAt === key;
  const endpoint = messageEndpoint(restricted);
  const count = useUnreadMessages();
  const preview = useResource<CursorPage<Message>>(open ? endpoint : null);
  const refresh = useEffectEvent(() => {
    if (open && !document.hidden) preview.reload();
  });
  useEffect(() => {
    const refreshVisible = () => { if (!document.hidden) refresh(); };
    const interval = window.setInterval(refreshVisible, 60_000);
    document.addEventListener('visibilitychange', refreshVisible);
    window.addEventListener('focus', refreshVisible);
    window.addEventListener(messageReadEvent, refreshVisible);
    return () => {
      window.clearInterval(interval);
      document.removeEventListener('visibilitychange', refreshVisible);
      window.removeEventListener('focus', refreshVisible);
      window.removeEventListener(messageReadEvent, refreshVisible);
    };
  }, []);
  useEffect(() => {
    if (!open) return;
    const frame = window.requestAnimationFrame(() => closeButton.current?.focus());
    return () => window.cancelAnimationFrame(frame);
  }, [open]);

  function close() {
    setOpenAt(undefined);
    anchor.current?.focus();
  }
  const unread = count.data?.unread ?? 0;
  const label = unread > 99 ? t('messagesUnreadCapped', { count: unread })
    : unread > 0 ? t('messagesUnread', { count: unread }) : t('pages.messages');
  const path = messagePath(restricted);
  return <ClickAwayListener onClickAway={() => { if (open) close(); }}>
    <Box onKeyDown={(event) => {
      if (open && event.key === 'Escape') { event.stopPropagation(); close(); }
    }}>
      <Tooltip title={label}>
        <IconButton ref={anchor} size="small" aria-label={label} aria-haspopup="dialog" aria-expanded={open}
          aria-controls={open ? id : undefined} onClick={() => {
            if (open) { setOpenAt(undefined); void navigate(path); }
            else { setOpenAt(key); count.reload(); }
          }}>
          {unread > 0 ? <Badge color="primary" badgeContent={unread} max={99} slotProps={{ badge: {
            'aria-hidden': true, sx: { pointerEvents: 'none', fontSize: '0.6875rem', height: 16, minWidth: 16, px: 0.5, top: -5, right: unread > 99 ? 4 : 1 },
          } }}>
            <NotificationsOutlined fontSize="small" />
          </Badge> : <NotificationsOutlined fontSize="small" />}
        </IconButton>
      </Tooltip>
      <Popper open={open} anchorEl={anchor.current} placement="bottom-end" sx={{ zIndex: (theme) => theme.zIndex.modal }}
        modifiers={[{ name: 'offset', options: { offset: [0, 8] } }, { name: 'preventOverflow', options: { padding: 8 } }]}>
        <Paper id={id} role="dialog" aria-labelledby={id + '-title'} elevation={8} sx={{
          width: 'min(22rem, calc(100vw - 1rem))', maxHeight: 'min(28rem, 75dvh)', overflow: 'auto', p: 1.5,
        }}>
          <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
            <Typography id={id + '-title'} variant="subtitle1">{t('management:messages.preview')}</Typography>
            <IconButton ref={closeButton} size="small" aria-label={t('management:messages.closePreview')} onClick={close}
              sx={{ minWidth: 40, minHeight: 40 }}><CloseOutlined fontSize="small" /></IconButton>
          </Stack>
          <Resource query={preview}>{({ data }) => data.length ? <List disablePadding>
            {data.slice(0, 5).map((message) => {
              const title = titleFor(message);
              return <Box component="li" key={message.id}>
                <ListItemButton component={Link} to={messagePath(restricted, message.id)} onClick={() => setOpenAt(undefined)} sx={{ px: 0.5, gap: 1 }}>
                  <ListItemText primary={title} secondary={format(message.created_at)}
                    slotProps={{ primary: { noWrap: true, title, sx: { fontWeight: message.read_at ? 400 : 700 } } }} />
                  {!message.read_at && <Typography variant="caption" color="primary.main" sx={{ flexShrink: 0, whiteSpace: 'nowrap' }}>
                    {t('management:messages.unread')}
                  </Typography>}
                </ListItemButton>
              </Box>;
            })}
          </List> : <Typography color="text.secondary">{t('management:messages.empty')}</Typography>}</Resource>
          <Button component={Link} to={path} fullWidth onClick={() => setOpenAt(undefined)}>{t('management:messages.viewAll')}</Button>
        </Paper>
      </Popper>
    </Box>
  </ClickAwayListener>;
}
