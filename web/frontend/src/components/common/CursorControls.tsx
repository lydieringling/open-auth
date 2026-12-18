import Button from '@mui/material/Button';
import MenuItem from '@mui/material/MenuItem';
import Select from '@mui/material/Select';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { pageSizes } from '../../hooks/useCursorPage';

export interface PagingProps {
  pageNumber: number;
  pageSize: number;
  count: number;
  changeSize: (size: number) => void;
  first?: () => void;
  previous?: () => void;
  next?: () => void;
  loading: boolean;
  beforeChange?: () => void;
}

export default function CursorControls({ pageNumber, pageSize, count, changeSize, first, previous, next, loading, beforeChange }: PagingProps) {
  const { t } = useTranslation('common');
  const move = (action?: () => void) => () => { beforeChange?.(); action?.(); };
  return <Stack direction="row" useFlexGap sx={{
    flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 1,
    pt: 1, borderTop: 1, borderColor: 'divider', typography: 'body2', minWidth: 0,
  }}>
    <Stack direction="row" useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 1.5 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <span>{t('paging.size')}</span>
        <Select size="small" variant="outlined" sx={{ minWidth: '5rem' }}
          inputProps={{ 'aria-label': t('paging.size') }} disabled={loading} value={pageSize}
          onChange={event => { beforeChange?.(); changeSize(Number(event.target.value)); }}>
          {pageSizes.map(size => <MenuItem key={size} value={size}>{size}</MenuItem>)}
        </Select>
      </Stack>
      <Typography role="status" variant="body2" color="text.secondary">
        {loading ? t('feedback.loading') : t('paging.summary', { page: pageNumber, count })}
      </Typography>
    </Stack>
    <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 0.5, ml: 'auto', '& button': { minWidth: 0, px: 1 } }}>
      <Button size="small" disabled={loading || !first} onClick={move(first)}>{t('paging.first')}</Button>
      <Button size="small" disabled={loading || !previous} onClick={move(previous)}>{t('actions.previousPage')}</Button>
      <Button size="small" disabled={loading || !next} onClick={move(next)}>{t('actions.nextPage')}</Button>
    </Stack>
  </Stack>;
}
