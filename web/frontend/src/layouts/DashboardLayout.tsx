import * as React from 'react';
import { useTheme } from '@mui/material/styles';
import useMediaQuery from '@mui/material/useMediaQuery';
import Box from '@mui/material/Box';
import Toolbar from '@mui/material/Toolbar';
import { Outlet } from 'react-router';
import { useTranslation } from 'react-i18next';
import useContentScroll from './useContentScroll';
import AppHeader from './AppHeader';
import DashboardSidebar from './DashboardSidebar';
import type { NavigationGroup } from './navigation';

export default function DashboardLayout({ navigation, actions, duties, children }: {
  navigation: NavigationGroup[];
  actions?: React.ReactNode;
  duties?: boolean;
  children?: React.ReactNode;
}) {
  const theme = useTheme();
  const { t } = useTranslation('navigation');

  const [isDesktopNavigationExpanded, setIsDesktopNavigationExpanded] =
    React.useState(true);
  const [isMobileNavigationExpanded, setIsMobileNavigationExpanded] =
    React.useState(false);

  const isOverMdViewport = useMediaQuery(theme.breakpoints.up('md'));

  const isNavigationExpanded = isOverMdViewport
    ? isDesktopNavigationExpanded
    : isMobileNavigationExpanded;

  const setIsNavigationExpanded = React.useCallback(
    (newExpanded: boolean) => {
      if (isOverMdViewport) {
        setIsDesktopNavigationExpanded(newExpanded);
      } else {
        setIsMobileNavigationExpanded(newExpanded);
      }
    },
    [
      isOverMdViewport,
      setIsDesktopNavigationExpanded,
      setIsMobileNavigationExpanded,
    ],
  );

  const layoutRef = React.useRef<HTMLDivElement>(null);
  const { main, onScroll } = useContentScroll();

  return (
    <Box
      ref={layoutRef}
      sx={{
        position: 'relative',
        display: 'flex',
        overflow: 'hidden',
        height: 'calc((1 - var(--template-frame-height, 0)) * 100dvh)',
        width: '100%',
      }}
    >
      <Box component="a" href="#main-content" onClick={(event) => { event.preventDefault(); main.current?.focus(); }}
        sx={{ position: 'absolute', top: 8, left: 8, zIndex: theme.zIndex.modal + 1, p: 1,
          bgcolor: 'background.paper', color: 'text.primary', transform: 'translateY(-150%)',
          '&:focus': { transform: 'none' } }}>
        {t('skipToContent')}
      </Box>
      <AppHeader
        menu={{ expanded: isNavigationExpanded, onToggle: setIsNavigationExpanded }}
        actions={actions}
        duties={duties}
      />
      <DashboardSidebar
        expanded={isNavigationExpanded}
        navigation={navigation}
        setExpanded={setIsNavigationExpanded}
        container={layoutRef?.current ?? undefined}
      />
      <Box
        sx={{
          display: 'flex',
          flexDirection: 'column',
          flex: 1,
          minWidth: 0,
        }}
      >
        <Toolbar sx={{ displayPrint: 'none' }} />
        <Box
          component="main"
          id="main-content"
          ref={main}
          tabIndex={-1}
          onScroll={onScroll}
          sx={{
            display: 'flex',
            flexDirection: 'column',
            flex: 1,
            overflow: 'auto',
            scrollPaddingTop: 'var(--page-title-height, 0px)',
          }}
        >
          {children ?? <Outlet />}
        </Box>
      </Box>
    </Box>
  );
}
