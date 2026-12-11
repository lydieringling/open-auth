import type { ReactNode } from 'react';
import { styled, useTheme } from '@mui/material/styles';
import Box from '@mui/material/Box';
import MuiAppBar from '@mui/material/AppBar';
import useMediaQuery from '@mui/material/useMediaQuery';
import IconButton from '@mui/material/IconButton';
import Toolbar from '@mui/material/Toolbar';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import MenuIcon from '@mui/icons-material/Menu';
import MenuOpenIcon from '@mui/icons-material/MenuOpen';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import { Link, useInRouterContext } from 'react-router';
import LanguageMenu from '../components/common/LanguageMenu';
import { BRAND_ICON, BRAND_NAME } from '../config/brand';
import ColorModeIconDropdown from '../theme/ColorModeIconDropdown';
import HeaderOptions from './HeaderOptions';
import DutyMenu from './DutyMenu';
import { useSessionState } from '../router/session';

const AppBar = styled(MuiAppBar)(({ theme }) => ({
  borderWidth: 0,
  borderBottomWidth: 1,
  borderStyle: 'solid',
  borderColor: (theme.vars ?? theme).palette.divider,
  boxShadow: 'none',
  zIndex: theme.zIndex.drawer + 1,
}));

interface AppHeaderProps {
  menu?: { expanded: boolean; onToggle: (expanded: boolean) => void };
  actions?: ReactNode;
  duties?: boolean;
}

export default function AppHeader({ menu, actions, duties }: AppHeaderProps) {
  const theme = useTheme();
  const { t } = useTranslation('navigation');
  const inRouter = useInRouterContext();
  const session = useSessionState();
  const compact = useMediaQuery(theme.breakpoints.down('sm'));

  const menuLabel = t(menu?.expanded ? 'collapse' : 'expand');
  const brand = (
    <Stack direction="row" sx={{ alignItems: 'center' }}>
      <Box component="img" src={BRAND_ICON} alt="" width={32} height={32} sx={{ display: 'block' }} />
      <Typography
        component="span"
        variant="h6"
        sx={{
          color: (theme.vars ?? theme).palette.primary.main,
          fontWeight: '700',
          ml: 1,
          whiteSpace: 'nowrap',
          lineHeight: 1,
          ...(menu && {
            '@media (max-width: 399px)': { fontSize: '1rem', ml: 0.75 },
            display: { xs: 'none', sm: 'block' },
          }),
        }}
      >
        {BRAND_NAME}
      </Typography>
    </Stack>
  );

  return (
    <AppBar color="inherit" position={menu ? 'absolute' : 'static'} sx={{ displayPrint: 'none' }}>
      <Toolbar sx={{ backgroundColor: 'inherit', mx: { xs: -0.75, sm: -1 } }}>
        <Stack
          direction="row"
          sx={{
            justifyContent: 'space-between',
            alignItems: 'center',
            width: '100%',
          }}
        >
          <Stack direction="row" sx={{ alignItems: 'center' }}>
            {menu && (
              <Box sx={{ mr: 1 }}>
                <Tooltip title={menuLabel} enterDelay={1000}>
                  <div>
                    <IconButton size="small" aria-label={menuLabel} onClick={() => menu.onToggle(!menu.expanded)}>
                      {menu.expanded ? <MenuOpenIcon /> : <MenuIcon />}
                    </IconButton>
                  </div>
                </Tooltip>
              </Box>
            )}
            {inRouter
              ? <Link to="/" aria-label={BRAND_NAME} style={{ textDecoration: 'none' }}>{brand}</Link>
              : <a href="/" aria-label={BRAND_NAME} style={{ textDecoration: 'none' }}>{brand}</a>}
          </Stack>
          <Stack
            direction="row"
            spacing={{ xs: menu ? 0.25 : 0.5, sm: 1 }}
            inert={session.status === 'checking' && Boolean(session.previous)}
            sx={{ alignItems: 'center', marginLeft: 'auto' }}
          >
            {menu && compact ? <HeaderOptions duties={duties} /> : <>
              <LanguageMenu />
              <ColorModeIconDropdown />
              {duties && <DutyMenu />}
            </>}
            {actions}
          </Stack>
        </Stack>
      </Toolbar>
    </AppBar>
  );
}
