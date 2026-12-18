import { useState } from 'react';
import InfoOutlined from '@mui/icons-material/InfoOutlined';
import ButtonBase from '@mui/material/ButtonBase';
import Popover from '@mui/material/Popover';
import StarRounded from '@mui/icons-material/StarRounded';
import StarBorderRounded from '@mui/icons-material/StarBorderRounded';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import type { PersonalApplication } from '../../api/management';
import StatusChip from '../../components/common/StatusChip';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import ApplicationLaunchButton from './ApplicationLaunchButton';
import ApplicationLogo from './ApplicationLogo';

export default function ApplicationCard({ app, restricted, compact = false, favorite, onFavorite, refresh }: {
  app: PersonalApplication; restricted: boolean; compact?: boolean; favorite?: boolean; onFavorite?: () => void; refresh: () => void;
}) {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const count = (app.base_member ? 1 : 0) + (app.base_duty ? 1 : 0) + app.sources.length;
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [keyboardFocus, setKeyboardFocus] = useState(false);
  const quick = app.available && app.quick_login;
  const details = <Stack spacing={1.25} sx={{
    width: 'min(22rem, calc(100vw - 40px))', p: 2, typography: 'body2', lineHeight: 1.6, overflowWrap: 'anywhere',
  }}>
    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', justifyContent: 'space-between' }}>
      <Typography variant="h6" sx={{ minWidth: 0 }}>{app.name}</Typography>
      <StatusChip state={app.state} />
    </Stack>
    <Typography variant="body2" color="text.secondary">{app.base_name}</Typography>
    <Box sx={{ borderBlock: '1px solid', borderColor: 'divider', py: 1 }}>
      <Typography variant="body2" sx={{ fontWeight: 600 }} color={quick ? 'success.main' : 'text.secondary'}>
        {t(quick ? 'workspace.quickAvailable' : 'workspace.quickUnavailable')}
      </Typography>
      {app.session_policy && <Typography variant="body2" color="text.secondary">
        {t('applications.sessionPolicy.label')} · {t(app.session_policy === 'autonomous' ? 'applications.sessionPolicy.autonomous' : 'applications.sessionPolicy.managed')}
      </Typography>}
      {app.entry_url && <Typography variant="body2" color="text.secondary">{app.entry_url}</Typography>}
    </Box>
    {restricted ? <span>{t('workspace.crossBaseUse')}</span> : <>
      <strong>{t('workspace.applicationSources', { count })}</strong>
      {count > 0 && <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {app.base_member && <li>{t('workspace.baseMembershipRule')}</li>}
        {app.base_duty && <li>{t('workspace.baseDutyRule')}</li>}
        {app.sources.map(source => <li key={source.id}>{source.organization} · {label(source.kind)}</li>)}
      </Box>}
    </>}
  </Stack>;
  const infoLabel = t('workspace.applicationDetails', { name: app.name });
  return <>
    <Tooltip describeChild title={anchor ? '' : details} placement="bottom-start" followCursor={!keyboardFocus}
      disableTouchListener disableInteractive enterDelay={250}
      slotProps={{ transition: { timeout: { enter: 100, exit: 0 } }, tooltip: { sx: {
        p: 0, maxWidth: 'none', maxHeight: '60dvh', overflow: 'hidden', color: 'text.primary',
        bgcolor: 'background.paper', border: 1, borderColor: 'divider', borderRadius: 1, boxShadow: 4,
      } } }}>
      <Stack component="section" aria-label={app.name}
        onFocusCapture={event => setKeyboardFocus(event.target.matches(':focus-visible'))}
        onBlurCapture={() => setKeyboardFocus(false)}
        onPointerMove={keyboardFocus ? () => setKeyboardFocus(false) : undefined}
        spacing={compact ? 1 : 1.5} sx={{
          minWidth: 0, p: compact ? 1.5 : 2, bgcolor: 'background.paper', border: 1, borderColor: 'divider', borderRadius: 1,
        }}>
        <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', minHeight: 40 }}>
          <ButtonBase aria-label={infoLabel} aria-haspopup="dialog" aria-expanded={Boolean(anchor)}
            onClick={event => setAnchor(event.currentTarget)} sx={{ borderRadius: 1, flexShrink: 0 }}>
            <ApplicationLogo app={app} />
            <InfoOutlined sx={{ position: 'absolute', bottom: -3, right: -3, fontSize: 16,
              bgcolor: 'background.paper', borderRadius: '50%', color: 'text.secondary' }} />
          </ButtonBase>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <ApplicationLaunchButton app={app} compact={compact} refresh={refresh} />
            {compact && <Typography component="div" variant="caption" color="text.secondary" noWrap>{app.base_name}</Typography>}
          </Box>
          {onFavorite && <IconButton sx={{ border: 0, bgcolor: 'transparent', '&:focus-visible': { outline: '2px solid' } }}
            aria-label={t(favorite ? 'workspace.unfavoriteApplication' : 'workspace.favoriteApplication', { name: app.name })}
            aria-pressed={favorite} onClick={onFavorite}>
            {favorite ? <StarRounded color="primary" /> : <StarBorderRounded />}
          </IconButton>}
        </Stack>
        {!compact && <Stack direction="row" spacing={1} sx={{ alignItems: 'center', justifyContent: 'space-between', minHeight: 28 }}>
          <Typography noWrap variant="body2">{app.base_name}</Typography>
          <StatusChip state={app.state} />
        </Stack>}
        <Box sx={{ pt: 1, borderTop: 1, borderColor: 'divider' }}>
          {app.entry_url ? <Link href={app.entry_url} target="_blank" rel="noopener noreferrer" underline="always"
            variant={compact ? 'caption' : 'body2'} color="text.secondary" noWrap sx={{ display: 'block', maxWidth: '100%', textUnderlineOffset: '3px',
              textDecoration: 'underline', '&::before': { content: 'none' } }}>{app.entry_url}</Link>
            : <Typography variant="body2" color="text.secondary">—</Typography>}
        </Box>
      </Stack>
    </Tooltip>
    {anchor && <Popover open anchorEl={anchor} onClose={() => setAnchor(null)}
      anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
      slotProps={{ paper: { role: 'dialog', 'aria-label': infoLabel, sx: {
        maxHeight: '70dvh', overflowY: 'auto', border: 1, borderColor: 'divider', borderRadius: 1,
      } } }}>
      {details}
    </Popover>}
  </>;
}
