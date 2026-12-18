import { useId, type ReactNode } from 'react';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';

export default function Section({ title, heading, action, children }: { title: string; heading?: ReactNode; action?: ReactNode; children: ReactNode }) {
  const titleId = useId();
  return (
    <Card component="section" aria-label={heading ? title : undefined} aria-labelledby={heading ? undefined : titleId} variant="outlined" sx={{ minWidth: 0, ...(heading && { bgcolor: 'background.paper' }) }}>
      <CardContent>
        <Stack spacing={2}>
          <Stack direction="row" useFlexGap sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 1 }}>
            {heading ? <Stack id={titleId} sx={{ minWidth: 0, flex: 1 }}>{heading}</Stack> : <Typography id={titleId} component="h2" variant="h6" sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>{title}</Typography>}
            {action}
          </Stack>
          {children}
        </Stack>
      </CardContent>
    </Card>
  );
}
