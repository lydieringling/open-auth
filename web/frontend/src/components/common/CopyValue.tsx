import { useState } from 'react';
import ContentCopyOutlined from '@mui/icons-material/ContentCopyOutlined';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';

export default function CopyValue({ value, label }: { value: string; label: string }) {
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
  return <Stack direction="row" useFlexGap sx={{ gap: 0.5, alignItems: 'center', flexWrap: 'wrap', minWidth: 0 }}>
    <Typography component="code" variant="caption" sx={{ overflowWrap: 'anywhere', fontFamily: 'monospace' }}>{value}</Typography>
    <Tooltip title={label}>
      <IconButton size="small" color="inherit" aria-label={label} onClick={() => void copy()}><ContentCopyOutlined fontSize="small" /></IconButton>
    </Tooltip>
    <Typography component="span" variant="caption" role="status">{status && t(`feedback.${status}`)}</Typography>
  </Stack>;
}
