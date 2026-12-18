import { useLayoutEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import {
  type GridPaginationModel,
  DataGrid, GridActionsCell, GridActionsCellItem, gridClasses, type DataGridProps, type GridColDef, type GridValidRowModel,
} from '@mui/x-data-grid';
import { enUS, zhCN } from '@mui/x-data-grid/locales';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { pageMeta } from '../../config/pageMeta';
import { resolveLocale, type Locale } from '../../i18n/locales';
import { pageSizes } from '../../hooks/useCursorPage';
import type { PagingProps } from './CursorControls';
import Button from '@mui/material/Button';
import { Failure } from './Feedback';

const gridLocales = {
  en: enUS.components.MuiDataGrid.defaultProps.localeText,
  'zh-CN': zhCN.components.MuiDataGrid.defaultProps.localeText,
} satisfies Record<Locale, DataGridProps['localeText']>;

export interface RecordAction {
  id: string;
  icon: ReactElement;
  label: string;
  onClick: () => void;
  color?: 'error' | 'warning';
}

export function recordActions<R extends GridValidRowModel>(
  headerName: string,
  getActions: (row: R) => RecordAction[],
  field = 'actions',
): GridColDef<R> {
  return {
    field,
    type: 'actions',
    headerName,
    renderCell: (params) => {
      const actions = getActions(params.row);
      const showInMenu = actions.length > 2;
      return (
        <GridActionsCell {...params}>
          {actions.map(({ id, icon, label, onClick }) => (
            <GridActionsCellItem key={id} icon={icon} label={label} onClick={onClick}
              {...(showInMenu ? { showInMenu: true } : { title: label })} />
          ))}
        </GridActionsCell>
      );
    },
  };
}

export default function RecordsGrid<R extends GridValidRowModel>({ rowPath, onRefresh, actions, error, paging, ...props }: DataGridProps<R> & {
  paging?: PagingProps & { pageKey: string };
  rowPath?: (row: R) => string | undefined;
  onRefresh: () => void;
  actions?: ReactNode;
  error?: unknown;
}) {
  const { i18n, t } = useTranslation('common');
  const navigate = useNavigate();
  const locale = resolveLocale(i18n.resolvedLanguage);

  const [local, setLocal] = useState<GridPaginationModel>({ page: 0, pageSize: 10 });
  const model = paging ? { page: paging.pageNumber - 1, pageSize: paging.pageSize } : local;
  const busy = Boolean(props.loading || paging?.loading);
  function paginate(next: GridPaginationModel) {
    if (!paging) {
      setLocal(next.pageSize === local.pageSize ? next : { ...next, page: 0 });
    } else if (!busy) {
      if (next.pageSize !== model.pageSize) paging.changeSize(next.pageSize);
      else if (next.page === 0) paging.first?.();
      else if (next.page === model.page + 1) paging.next?.();
      else if (next.page === model.page - 1) paging.previous?.();
    }
  }
  const container = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    container.current?.querySelector('.MuiDataGrid-virtualScroller')?.scrollTo({ top: 0 });
  }, [paging?.pageKey, model.page, model.pageSize]);
  useLayoutEffect(() => {
    const box = container.current;
    if (!box) return;
    const measure = () => {
      const grid = box.querySelector<HTMLElement>('.MuiDataGrid-root');
      const viewport = grid?.querySelector<HTMLElement>('.MuiDataGrid-virtualScroller');
      const row = grid?.querySelector<HTMLElement>('.MuiDataGrid-row');
      if (!grid || !viewport || !row) return;
      const header = grid.querySelector<HTMLElement>('.MuiDataGrid-columnHeaders');
      const scrollbar = grid.querySelector<HTMLElement>('.MuiDataGrid-scrollbar--horizontal');
      const chrome = grid.offsetHeight - viewport.clientHeight + (header?.offsetHeight ?? 0) + (scrollbar?.offsetHeight ?? 0);
      const height = Math.ceil(chrome + 5 * row.getBoundingClientRect().height) + 'px';
      if (box.style.minHeight !== height) box.style.minHeight = height;
    };
    const resize = new ResizeObserver(measure);
    const observe = () => {
      resize.disconnect();
      resize.observe(box);
      box.querySelectorAll('.MuiDataGrid-columnHeaders,.MuiDataGrid-toolbar,.MuiDataGrid-footerContainer,.MuiDataGrid-row:first-child,.MuiDataGrid-scrollbar--horizontal').forEach(el => resize.observe(el));
      measure();
    };
    const changes = new MutationObserver(observe);
    changes.observe(box, { childList: true, subtree: true });
    observe();
    return () => { changes.disconnect(); resize.disconnect(); };
  }, [error]);

  function openRow(row: R) {
    const path = rowPath?.(row);
    if (path) void navigate(path);
  }

  return (
    <Stack spacing={1.5} sx={{ minWidth: 0 }}>
      {actions && <Stack direction="row" useFlexGap sx={{ alignItems: 'center', justifyContent: 'flex-end', flexWrap: 'wrap', gap: 1 }}>
        {actions}
      </Stack>}
      {error !== undefined ? <>
        <Failure error={error} retry={onRefresh} />
        {paging?.first && <Button sx={{ alignSelf: 'flex-end' }} onClick={paging.first}>{t('paging.first')}</Button>}
      </> : (
        <Box ref={container} sx={{
          display: 'flex',
          flexDirection: 'column',
          minWidth: 0,
          minHeight: 440,
          maxHeight: 'clamp(280px, 55dvh, 480px)',
          // Allow wrapped pagination to grow instead of scrolling inside a 52px footer.
          [`& .${gridClasses.footerContainer}`]: { flexShrink: 0, containerType: 'inline-size' },
          [`& .${gridClasses.row}.record-link`]: { cursor: 'pointer' },
        }}>
          <DataGrid<R>
            nonce={pageMeta('csp-nonce') || undefined}
            disableEval
            disableRowSelectionOnClick
            paginationModel={model}
            onPaginationModelChange={paginate}
            {...(paging && { paginationMode: 'server' as const, rowCount: -1 })}
            showToolbar
            pageSizeOptions={pageSizes}
            localeText={gridLocales[locale]}
            slotProps={{
              loadingOverlay: { variant: 'skeleton', noRowsVariant: 'skeleton' },
              basePagination: { material: {
                showFirstButton: true,
                disabled: busy,
                labelRowsPerPage: t('paging.size'),
                getItemAriaLabel: type => type === 'first' ? t('paging.first')
                  : type === 'previous' ? t('actions.previousPage') : t('actions.nextPage'),
                // Cursor responses have no total. Keep MUI's range for local grids.
                ...(paging && { labelDisplayedRows: () => busy ? t('feedback.loading')
                  : t('paging.summary', { page: paging.pageNumber, count: paging.count }) }),
                slotProps: {
                  select: { variant: 'outlined', size: 'small', inputProps: { 'aria-label': t('paging.size') } },
                  ...(paging && { actions: { nextButton: { disabled: busy || !paging.next } } }),
                },
                sx: {
                  maxHeight: 'none', overflow: 'visible', minWidth: 0,
                  '@container (max-width: 440px)': {
                    '& .MuiTablePagination-toolbar': {
                      display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) auto', justifyItems: 'end',
                    },
                    '& .MuiTablePagination-selectLabel, & .MuiTablePagination-displayedRows': {
                      m: 0, justifySelf: 'start', whiteSpace: 'normal',
                    },
                  },
                  '& .MuiTablePagination-toolbar': { flexWrap: 'wrap', justifyContent: 'flex-end', px: 1, py: 0.5, gap: 1 },
                  '& .MuiTablePagination-spacer': { display: 'none' },
                  '& .MuiTablePagination-selectLabel': { display: 'block' },
                  '& .MuiTablePagination-input': { display: 'inline-flex', minWidth: '5rem', mx: 0 },
                  '& .MuiTablePagination-actions': { ml: 0, display: 'flex', gap: 0.5 },
                },
              } },
              baseIconButton: { size: 'small' },
            }}
            {...props}
            {...(rowPath && {
              getRowClassName: (params) => [props.getRowClassName?.(params), rowPath(params.row) && 'record-link'].filter(Boolean).join(' '),
              onRowClick: (params, event) => {
                if (event.target instanceof Element && !event.target.closest('button, a, input, [role="button"], [role="combobox"]')) {
                  openRow(params.row);
                }
              },
              onCellKeyDown: (params, event) => {
                if (event.key === 'Enter' && !event.repeat && event.target === event.currentTarget && params.colDef.type !== 'actions' && rowPath(params.row)) {
                  event.defaultMuiPrevented = true;
                  openRow(params.row);
                }
              },
            })}
          />
        </Box>
      )}
    </Stack>
  );
}
