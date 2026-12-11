import * as React from 'react';
import { useTheme, type Theme } from '@mui/material/styles';
import useMediaQuery from '@mui/material/useMediaQuery';
import Box from '@mui/material/Box';
import Chip from '@mui/material/Chip';
import Drawer from '@mui/material/Drawer';
import List from '@mui/material/List';
import Toolbar from '@mui/material/Toolbar';
import type {} from '@mui/material/themeCssVarsAugmentation';
import { useTranslation } from 'react-i18next';
import { matchPath, useLocation } from 'react-router';
import { BRAND_NAME } from '../config/brand';
import type { NavigationGroup } from './navigation';
import DashboardSidebarContext from './context/DashboardSidebarContext';
import { DRAWER_WIDTH, MINI_DRAWER_WIDTH } from './constants';
import DashboardSidebarPageItem from './DashboardSidebarPageItem';
import DashboardSidebarHeaderItem from './DashboardSidebarHeaderItem';
import DashboardSidebarDividerItem from './DashboardSidebarDividerItem';
import getDrawerSxTransitionMixin from './mixins';

export interface DashboardSidebarProps {
  expanded?: boolean;
  navigation: NavigationGroup[];
  setExpanded: (expanded: boolean) => void;
  disableCollapsibleSidebar?: boolean;
  container?: Element;
}

export default function DashboardSidebar({
  expanded = true,
  navigation,
  setExpanded,
  disableCollapsibleSidebar = false,
  container,
}: DashboardSidebarProps) {
  const theme = useTheme();
  const { t } = useTranslation('navigation');

  const { pathname, search } = useLocation();
  const params = new URLSearchParams(search);
  const selectedPage = navigation.flatMap((group) => group.items)
    .filter((item) => {
      const [path, query] = item.path.split('?');
      if (!matchPath({ path, end: ['/', '/account', '/system', '/orgs'].includes(path) }, pathname)) return false;
      return !query || [...new URLSearchParams(query)].every(([key, value]) => params.get(key) === value);
    })
    .sort((a, b) => b.path.length - a.path.length)[0]?.path;

  const isOverSmViewport = useMediaQuery(theme.breakpoints.up('sm'));
  const isOverMdViewport = useMediaQuery(theme.breakpoints.up('md'));
  const isTemporaryViewport = !isOverSmViewport || (disableCollapsibleSidebar && !isOverMdViewport);
  const prefersReducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)');
  const shouldReduceDrawerMotion =
    theme.motion.reducedMotion === 'always' ||
    (theme.motion.reducedMotion === 'system' && prefersReducedMotion);
  const drawerEnteringDuration = shouldReduceDrawerMotion
    ? 0
    : theme.transitions.duration.enteringScreen;

  const [isFullyExpanded, setIsFullyExpanded] = React.useState(expanded);

  React.useEffect(() => {
    if (expanded) {
      if (drawerEnteringDuration === 0) {
        setIsFullyExpanded(true);
        return undefined;
      }

      const drawerWidthTransitionTimeout = setTimeout(() => {
        setIsFullyExpanded(true);
      }, drawerEnteringDuration);

      return () => clearTimeout(drawerWidthTransitionTimeout);
    }

    setIsFullyExpanded(false);

    return undefined;
  }, [drawerEnteringDuration, expanded]);

  const mini = !disableCollapsibleSidebar && !expanded;

  const handleSetSidebarExpanded = React.useCallback(
    (newExpanded: boolean) => () => {
      setExpanded(newExpanded);
    },
    [setExpanded],
  );

  const handlePageItemClick = React.useCallback(() => {
    if (isTemporaryViewport) setExpanded(false);
  }, [isTemporaryViewport, setExpanded]);

  const hasDrawerTransitions =
    isOverSmViewport && (!disableCollapsibleSidebar || isOverMdViewport);

  const getDrawerContent = React.useCallback(
    () => (
      <React.Fragment>
        <Toolbar sx={{ flexShrink: 0 }} />
        <Box
          component="nav"
          aria-label={t('primary')}
          sx={[
            {
              flex: 1,
              minHeight: 0,
              overflow: 'auto',
              scrollbarGutter: mini ? 'stable' : 'auto',
              overflowX: 'hidden',
              pt: !mini ? 0 : 2,
            },
            hasDrawerTransitions
              ? getDrawerSxTransitionMixin(isFullyExpanded, 'padding')
              : null,
          ]}
        >
          <List
            dense
            sx={{
              padding: mini ? 0 : 0.5,
              mb: 4,
              width: mini ? MINI_DRAWER_WIDTH : 'auto',
            }}
          >
            {navigation.map((group, index) => (
              <React.Fragment key={group.id}>
                {index > 0 && <DashboardSidebarDividerItem />}
                <DashboardSidebarHeaderItem>{group.id === 'public' ? BRAND_NAME : t(`groups.${group.id}`)}</DashboardSidebarHeaderItem>
                {group.items.map((item) => (
                  <DashboardSidebarPageItem
                    key={item.path}
                    title={t(item.titleKey)}
                    icon={item.icon}
                    href={item.path}
                    action={item.count === undefined ? undefined : <Chip size="small" label={item.count} />}
                    selected={selectedPage === item.path}
                  />
                ))}
              </React.Fragment>
            ))}
          </List>
        </Box>
      </React.Fragment>
    ),
    [mini, hasDrawerTransitions, isFullyExpanded, navigation, selectedPage, t],
  );

  const getDrawerSharedSx = React.useCallback(
    (isTemporary: boolean) => (drawerTheme: Theme) => {
      const drawerWidth = mini ? MINI_DRAWER_WIDTH : DRAWER_WIDTH;
      const widthTransitionStyles = getDrawerSxTransitionMixin(
        expanded,
        'width',
      )(drawerTheme);

      return {
        displayPrint: 'none',
        width: drawerWidth,
        flexShrink: 0,
        ...widthTransitionStyles,
        overflowX: 'hidden',
        ...(isTemporary ? { position: 'absolute' } : {}),
        [`& .MuiDrawer-paper`]: {
          position: 'absolute',
          width: drawerWidth,
          boxSizing: 'border-box',
          backgroundImage: 'none',
          ...widthTransitionStyles,
          overflow: 'hidden',
        },
      };
    },
    [expanded, mini],
  );

  const sidebarContextValue = React.useMemo(() => {
    return {
      onPageItemClick: handlePageItemClick,
      mini,
      fullyExpanded: isFullyExpanded,
      hasDrawerTransitions,
    };
  }, [
    handlePageItemClick,
    mini,
    isFullyExpanded,
    hasDrawerTransitions,
  ]);

  return (
    <DashboardSidebarContext.Provider value={sidebarContextValue}>
      {isTemporaryViewport ? <Drawer
        container={container}
        variant="temporary"
        open={expanded && isTemporaryViewport}
        onClose={handleSetSidebarExpanded(false)}
        ModalProps={{
          keepMounted: true, // Better open performance on mobile.
        }}
        sx={[
          {
            display: {
              xs: 'block',
              sm: disableCollapsibleSidebar ? 'block' : 'none',
              md: 'none',
            },
          },
          getDrawerSharedSx(true),
        ]}
      >
        {getDrawerContent()}
      </Drawer> : <Drawer
        variant="permanent"
        sx={getDrawerSharedSx(false)}
      >
        {getDrawerContent()}
      </Drawer>}
    </DashboardSidebarContext.Provider>
  );
}
