import * as React from 'react';
import { styled } from '@mui/material/styles';
import Box from '@mui/material/Box';
import Breadcrumbs, { breadcrumbsClasses } from '@mui/material/Breadcrumbs';
import Container, { ContainerProps } from '@mui/material/Container';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import MuiLink from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import AdminPanelSettingsOutlined from '@mui/icons-material/AdminPanelSettingsOutlined';
import ArrowBackRounded from '@mui/icons-material/ArrowBackRounded';
import BadgeOutlined from '@mui/icons-material/BadgeOutlined';
import NavigateNextRoundedIcon from '@mui/icons-material/NavigateNextRounded';
import RefreshRounded from '@mui/icons-material/RefreshRounded';
import SwapHorizRounded from '@mui/icons-material/SwapHorizRounded';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useWorkspace } from '../../router/workspaceContext';
import { useDocumentTitle } from '../../hooks/useDocumentTitle';

const PageContentHeader = styled('header')(({ theme }) => ({
  display: 'flex',
  flexWrap: 'wrap',
  alignItems: 'center',
  gap: theme.spacing(1),
}));

const PageHeaderBreadcrumbs = styled(Breadcrumbs)(({ theme }) => ({
  margin: theme.spacing(1, 0),
  [`& .${breadcrumbsClasses.separator}`]: {
    color: (theme.vars || theme).palette.action.disabled,
    margin: 1,
  },
  [`& .${breadcrumbsClasses.ol}`]: {
    alignItems: 'center',
  },
  [`& .${breadcrumbsClasses.li}`]: {
    minWidth: 0,
    overflowWrap: 'anywhere',
  },
}));

export interface Breadcrumb {
  title: string;
  path?: string;
}
type PageBack = { label?: string } & ({ to: string } | { onClick: () => void });

export interface PageContainerProps extends ContainerProps {
  children?: React.ReactNode;
  title?: string;
  description?: string;
  breadcrumbs?: Breadcrumb[];
  titleTools?: React.ReactNode;
  onRefresh?: () => void;
  back?: PageBack;
  scopeTarget?: string;
}

function PageFrame({ children }: { children: React.ReactNode }) {
  return (
    <Container sx={{ flex: 1, display: 'flex', flexDirection: 'column', minWidth: 0 }}>
      <Stack sx={{ flex: 1, pt: 2, pb: 4, minWidth: 0 }}>{children}</Stack>
    </Container>
  );
}

export function PageSkeleton({ label, scope, children }: {
  label: string;
  scope?: 'organization' | 'system';
  children?: React.ReactNode;
}) {
  return (
    <PageFrame>
      <Stack role="status" aria-label={label} spacing={2}>
        <Stack spacing={0.75}>
          <PageHeaderBreadcrumbs aria-hidden="true">
            <Skeleton animation="wave" width="7rem" height={22} />
          </PageHeaderBreadcrumbs>
          <PageContentHeader>
            <Skeleton animation="wave" variant="rounded" width="min(12rem, 100%)" height={26} />
            <Skeleton animation="wave" variant="rounded" width={40} height={40} sx={{ marginInlineStart: 'auto' }} />
          </PageContentHeader>
          {scope && <Skeleton animation="wave" variant="rounded" height={scope === 'organization' ? 46 : 30} />}
        </Stack>
        {children ?? <Skeleton animation="wave" variant="rounded" height={120} />}
      </Stack>
    </PageFrame>
  );
}

export default function PageContainer(props: PageContainerProps) {
  const { children, breadcrumbs, title, description, onRefresh, back, scopeTarget } = props;
  useDocumentTitle(title);
  const header = React.useRef<HTMLElement>(null);
  const crumbs = React.useRef<HTMLElement>(null);
  React.useLayoutEffect(() => {
    const bar = header.current;
    const viewport = bar?.closest('main');
    if (!bar || !viewport) return;
    // Anchor jumps and keyboard navigation must clear the actual wrapped title.
    const measure = () => viewport.style.setProperty('--page-title-height', bar.offsetHeight + 'px');
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(bar);
    // The breadcrumb's trailing margin ends exactly where the sticky bar begins.
    const trail = crumbs.current;
    const divider = trail && new IntersectionObserver(([entry]) => {
      bar.toggleAttribute('data-stuck', !entry.isIntersecting && entry.boundingClientRect.bottom <= entry.rootBounds!.top);
    }, { root: viewport, rootMargin: getComputedStyle(trail).marginBottom + ' 0px 0px' });
    if (trail) divider?.observe(trail);
    return () => {
      divider?.disconnect();
      observer.disconnect();
      viewport.style.removeProperty('--page-title-height');
    };
  }, [title]);
  const [revision, setRevision] = React.useState(0);
  const { t } = useTranslation(['navigation', 'common']);
  const workspace = useWorkspace();
  const scope = workspace.kind === 'organization' ? { title: t('pages.orgWorkspace'), path: '/orgs' }
    : workspace.kind === 'system' ? { title: t('pages.system'), path: workspace.root } : undefined;
  const trail = scope && title !== scope.title && !breadcrumbs?.some((crumb) => crumb.path === scope.path || crumb.title === scope.title)
    ? [scope, ...(breadcrumbs ?? [])] : breadcrumbs;
  const backLabel = back?.label ?? t('common:actions.back');
  const heading = <Typography component="h1" variant="h5" tabIndex={-1}
    sx={{ flex: '1 1 0', minWidth: 'min(4em, 100%)', fontWeight: 600, overflowWrap: 'anywhere',
      maxHeight: 'max(3rem, 25dvh)', overflowY: 'auto' }}>{title}</Typography>;
  const refreshLabel = t('common:actions.refresh');
  const refresh = onRefresh ?? (() => setRevision((value) => value + 1));

  return (
    <PageFrame>
      <PageHeaderBreadcrumbs ref={crumbs} aria-label={t('breadcrumbs')} separator={<NavigateNextRoundedIcon fontSize="small" />}>
        {trail?.map((breadcrumb, index) => breadcrumb.path ? (
          <MuiLink key={index} component={Link} underline="hover" color="inherit" to={breadcrumb.path}>{breadcrumb.title}</MuiLink>
        ) : (
          <Typography key={index} aria-current={index === trail.length - 1 ? 'page' : undefined}
            sx={index === trail.length - 1 ? { color: 'text.primary', fontWeight: 600 } : undefined}>{breadcrumb.title}</Typography>
        ))}
      </PageHeaderBreadcrumbs>
      {title && <PageContentHeader ref={header} sx={{
        position: 'sticky', top: 0, zIndex: 1, py: 1, bgcolor: 'background.default',
        '&[data-stuck]': {
          boxShadow: (theme) => `0 1px 0 ${(theme.vars ?? theme).palette.divider}`,
        },
        '@supports (backdrop-filter: blur(1px))': {
          backgroundColor: (theme) => `color-mix(in srgb, ${(theme.vars ?? theme).palette.background.default} 86%, transparent)`,
          backdropFilter: 'blur(16px) saturate(145%)',
        },
        '@media print': { position: 'static' },
      }}>
        {props.titleTools ? (
          <Box sx={{
            display: { xs: 'contents', sm: 'flex' }, alignItems: 'center', gap: 1, flex: 1, minWidth: 0,
            maxHeight: 'max(4rem, 25dvh)', overflowY: 'auto', py: 1, my: -1,
            '& > h1': { maxHeight: { sm: 'none' }, overflowY: { sm: 'visible' } },
          }}>
            {heading}
            {props.titleTools}
          </Box>
        ) : heading}
        <Stack direction="row" useFlexGap sx={{
          alignSelf: 'flex-start', alignItems: 'center', justifyContent: 'flex-end', flexWrap: 'wrap',
          maxWidth: '100%', marginInlineStart: 'auto', gap: 1,
        }}>
          <Tooltip title={refreshLabel}>
            <IconButton size="medium" aria-label={refreshLabel} onClick={refresh}><RefreshRounded fontSize="small" /></IconButton>
          </Tooltip>
          {back && ('to' in back ? (
            <Button variant="contained" component={Link} to={back.to} startIcon={<ArrowBackRounded />} sx={{ whiteSpace: 'nowrap' }}>
              {backLabel}
            </Button>
          ) : (
            <Button variant="contained" onClick={back.onClick} startIcon={<ArrowBackRounded />} sx={{ whiteSpace: 'nowrap' }}>
              {backLabel}
            </Button>
          ))}
        </Stack>
      </PageContentHeader>}
      {description && <Typography variant="body2" color="text.secondary">{description}</Typography>}
      {workspace.kind !== 'personal' && (
        <Stack direction="row" useFlexGap sx={{
          mt: 0.5, px: 1.25, py: 0.5, gap: 1, flexWrap: 'wrap', alignItems: 'center',
          border: 1, borderColor: 'divider', borderInlineStartWidth: 3,
          borderInlineStartColor: (theme) => workspace.kind === 'organization'
            ? (theme.vars || theme).palette.primary.main : (theme.vars || theme).palette.text.secondary,
          borderRadius: 1, bgcolor: 'background.paper',
        }}>
          {workspace.kind === 'organization'
            ? <BadgeOutlined fontSize="small" sx={{ color: 'primary.main' }} />
            : <AdminPanelSettingsOutlined fontSize="small" color="action" />}
          <Typography variant="body2" sx={{ fontWeight: 600, minWidth: 0, overflowWrap: 'anywhere' }}>
            {workspace.kind === 'organization' ? t('scope.actingOrganization') + ' · ' + workspace.name : t('scope.systemWorkspace')}
          </Typography>
          {scopeTarget && <Typography variant="body2" color="text.secondary" sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
            {t('scope.currentTarget')} · {scopeTarget}
          </Typography>}
          {workspace.kind === 'organization' && (
            <Button component={Link} to="/orgs" variant="outlined" size="small" startIcon={<SwapHorizRounded />}
              sx={{ ml: 'auto' }}>{t('scope.switchOrganization')}</Button>
          )}
        </Stack>
      )}
      <Box key={revision} sx={{ mt: 2, isolation: 'isolate', flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 2 }}>{children}</Box>
    </PageFrame>
  );
}
