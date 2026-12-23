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
import ReactMarkdown, { type Components, type ExtraProps } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { documents, integrationPath } from '../../api/integration';
import { Resource } from '../../components/common/Feedback';
import type { useResource } from '../../hooks/useResource';
import ManualFlowchart, { parseFlowchart } from './ManualFlowchart';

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

function Heading({ id, children, chapter = false, linked = false }: { id: string; children: ReactNode; chapter?: boolean; linked?: boolean }) {
  return <Typography component={chapter ? 'h2' : 'h3'} variant={chapter ? 'h5' : 'h6'} id={id} tabIndex={-1}>
    {linked ? children : <Link component={RouterLink} to={'#' + encodeURIComponent(id)} color="inherit" underline="hover">{children}</Link>}
  </Typography>;
}

function headingFragment(node?: ExtraProps['node']) {
  const link = node?.children.length === 1 ? node.children[0] : undefined;
  const href = link?.type === 'element' && link.tagName === 'a' ? link.properties.href : undefined;
  if (typeof href !== 'string' || !href.startsWith('#') || href.length <= 1) return;
  try { return decodeURIComponent(href.slice(1)); }
  catch { return; }
}

function DocumentCode({ children, node }: { children?: ReactNode } & ExtraProps) {
  const code = node?.children[0];
  if (code?.type === 'element' && code.tagName === 'code' &&
    Array.isArray(code.properties.className) && code.properties.className.includes('language-mermaid') &&
    code.children.length === 1 && code.children[0].type === 'text') {
    const chart = parseFlowchart(code.children[0].value);
    if (chart) return <ManualFlowchart chart={chart} />;
  }
  return <TableContainer component="pre" tabIndex={0}>{children}</TableContainer>;
}

const components: Components = {
  h1: ({ children }) => <Typography variant="body2" color="text.secondary">{children}</Typography>,
  p: ({ children }) => <Typography component="p">{children}</Typography>,
  pre: DocumentCode,
  table: DocumentTable,
  thead: ({ children }) => <TableHead>{children}</TableHead>,
  tbody: ({ children }) => <TableBody>{children}</TableBody>,
  tr: ({ children }) => <TableRow>{children}</TableRow>,
  th: ({ children }) => <TableCell>{children}</TableCell>,
  td: ({ children }) => <TableCell>{children}</TableCell>,
};

export function ManualMarkdown({ text, source }: { text: string; source?: DocumentId }) {
  function subheading(children: ReactNode, node?: ExtraProps['node'], chapter = false) {
    const fragment = headingFragment(node);
    const slug = fragment ?? (typeof children === 'string'
      ? children.trim().toLowerCase().replace(/[^\p{L}\p{N}\s-]/gu, '').replace(/\s+/g, '-')
      : 'section-' + node?.position?.start.line);
    return <Heading id={source ? source + '-' + slug : slug} chapter={chapter} linked={Boolean(fragment)}>{children}</Heading>;
  }

  return <ReactMarkdown skipHtml disallowedElements={['img']} remarkPlugins={[remarkGfm]} components={{
    ...components,
    // An explicit link in a heading keeps old fragments usable after a rename.
    h2: ({ children, node }) => subheading(children, node, !source),
    h3: ({ children, node }) => subheading(children, node),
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
      ? <ManualMarkdown source={id} text={i18n.resolvedLanguage === 'en' ? { guide, protocol }[id] : text.replaceAll('跨基地账号', '集团账号')} />
      : <Alert severity="info">{t('manual.documents.empty')}</Alert>}
    </Resource>
  </Box>;
}
