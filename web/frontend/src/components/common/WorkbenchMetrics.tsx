import Box from '@mui/material/Box';
import Card from '@mui/material/Card';
import CardActionArea from '@mui/material/CardActionArea';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Link } from 'react-router';

interface Metric { title: string; value?: number; to?: string }

export default function WorkbenchMetrics({ items }: { items: Metric[] }) {
  const available = items.filter((item) => item.value !== undefined);
  if (!available.length) return null;
  return <Box sx={{ display: 'grid', gap: 1.25, gridTemplateColumns: { xs: 'repeat(2, minmax(0, 1fr))', lg: 'repeat(4, minmax(0, 1fr))' } }}>
    {available.map(({ title, value, to }) => {
      const content = <Stack spacing={0.5} sx={{ p: { xs: 1.5, sm: 2 }, overflowWrap: 'anywhere' }}>
        <Typography variant="body2" color="text.secondary">{title}</Typography>
        <Typography component="span" variant="h5" sx={{ fontVariantNumeric: 'tabular-nums' }}>{value}</Typography>
      </Stack>;
      return <Card variant="outlined" key={title}>
        {to ? <CardActionArea component={Link} to={to} sx={{ height: '100%' }}>{content}</CardActionArea> : content}
      </Card>;
    })}
  </Box>;
}
