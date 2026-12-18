import { type ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import guide from '../../i18n/en/guide.md?raw';
import protocol from '../../i18n/en/protocol.md?raw';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink } from 'react-router';
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { documents, integrationPath } from '../../api/integration';
import { Resource } from '../../components/common/Feedback';
import type { useResource } from '../../hooks/useResource';

type DocumentId = keyof typeof documents;

function DocumentTable({ children }: { children?: ReactNode }) {
  const { t } = useTranslation('public');
  return (
    <TableContainer role="region" aria-label={t('manual.documents.tableLabel')} tabIndex={0}>
      <Table size="small" sx={{ minWidth: '38rem' }}>{children}</Table>
    </TableContainer>
  );
}

function manualLink(href: string, source?: DocumentId) {
  const [path, fragment] = href.split('#');
  if (path === integrationPath) return '#integration';
  const target = path ? (Object.keys(documents) as DocumentId[]).find((id) => documents[id].path === path) : source;
  if (target) return '#' + target + (fragment ? '-' + fragment : '');
  if (href.startsWith('#')) return href;
}

function Heading({ id, children, chapter = false }: { id: string; children: ReactNode; chapter?: boolean }) {
  return <Typography component={chapter ? 'h2' : 'h3'} variant={chapter ? 'h5' : 'h6'} id={id} tabIndex={-1}>
    <Link component={RouterLink} to={'#' + encodeURIComponent(id)} color="inherit" underline="hover">{children}</Link>
  </Typography>;
}

const components: Components = {
  h1: ({ children }) => <Typography variant="body2" color="text.secondary">{children}</Typography>,
  p: ({ children }) => <Typography component="p">{children}</Typography>,
  pre: ({ children }) => <TableContainer component="pre" tabIndex={0}>{children}</TableContainer>,
  table: DocumentTable,
  thead: ({ children }) => <TableHead>{children}</TableHead>,
  tbody: ({ children }) => <TableBody>{children}</TableBody>,
  tr: ({ children }) => <TableRow>{children}</TableRow>,
  th: ({ children }) => <TableCell>{children}</TableCell>,
  td: ({ children }) => <TableCell>{children}</TableCell>,
};

export function ManualMarkdown({ text, source }: { text: string; source?: DocumentId }) {
  function subheading(children: ReactNode, line?: number) {
    const slug = typeof children === 'string'
      ? children.trim().toLowerCase().replace(/[^\p{L}\p{N}\s-]/gu, '').replace(/\s+/g, '-')
      : 'section-' + line;
    return <Heading id={source ? source + '-' + slug : slug}>{children}</Heading>;
  }

  return <ReactMarkdown skipHtml disallowedElements={['img']} remarkPlugins={[remarkGfm]} components={{
    ...components,
    h2: ({ children, node }) => {
      if (source) return subheading(children, node?.position?.start.line);
      // Local chapter headings carry their stable fragment in a Markdown link.
      const link = node?.children[0];
      const href = link?.type === 'element' ? link.properties.href : undefined;
      return <Typography component="h2" variant="h5" tabIndex={-1}
        id={typeof href === 'string' ? href.slice(1) : undefined}>{children}</Typography>;
    },
    h3: ({ children, node }) => subheading(children, node?.position?.start.line),
    a: ({ href, children }) => {
      const to = href && manualLink(href, source);
      return to ? <Link component={RouterLink} to={to}>{children}</Link> : <Link href={href}>{children}</Link>;
    },
  }}>{text}</ReactMarkdown>;
}

export default function IntegrationDocument({ id, query }: {
  id: DocumentId; query: ReturnType<typeof useResource<string>>;
}) {
  const { t, i18n } = useTranslation(['public', 'navigation']);
  return <Box component="section" aria-labelledby={id}>
    <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, alignItems: 'center', justifyContent: 'space-between' }}>
      <Heading id={id} chapter>{t(`navigation:pages.${id}`)}</Heading>
      <Button href={documents[id].path} size="small" variant="outlined">{t('manual.documents.viewSource')}</Button>
    </Box>
    <Resource query={query} loadingShape="article">{(text) => text.trim()
      ? <ManualMarkdown source={id} text={i18n.resolvedLanguage === 'en' ? { guide, protocol }[id] : text} />
      : <Alert severity="info">{t('manual.documents.empty')}</Alert>}
    </Resource>
  </Box>;
}
