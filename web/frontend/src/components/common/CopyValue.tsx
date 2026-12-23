import { useState } from 'react';
import ContentCopyOutlined from '@mui/icons-material/ContentCopyOutlined';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';

export default function CopyValue({ value, label, caption }: { value: string; label: string; caption?: string }) {
  const { t } = useTranslation('common');
  const [status, setStatus] = useState<'copied' | 'copyFailed'>();
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setStatus('copied');
    } catch {
      setStatus('copyFailed');
    }
  }
  const code = <Typography component="code" variant="caption" sx={{ overflowWrap: 'anywhere', fontFamily: 'monospace' }}>{value}</Typography>;
  const button = (
    <Tooltip title={label}>
      <IconButton size="small" color="inherit" aria-label={label} onClick={() => void copy()}
        sx={{ width: '1.5rem', height: '1.5rem', p: 0.25, flexShrink: 0, '& .MuiSvgIcon-root': { fontSize: '0.875rem' } }}>
        <ContentCopyOutlined fontSize="small" />
      </IconButton>
    </Tooltip>
  );
  const feedback = <Typography component="span" variant="caption" role="status">{status && t(`feedback.${status}`)}</Typography>;

  if (caption) return <Stack spacing={0.25} sx={{ minWidth: 0 }}>
    <Stack direction="row" useFlexGap sx={{ alignItems: 'center', gap: 0.5, flexWrap: 'wrap' }}>
      <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{caption}</Typography>
      {feedback}{button}
    </Stack>
    {code}
  </Stack>;

  return <Stack direction="row" useFlexGap sx={{ gap: 0.5, alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
    {code}{button}{feedback}
  </Stack>;
}
