import { useLayoutEffect, useRef, useState } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink } from 'react-router';
import { getDocument } from '../../api/client';
import { documents } from '../../api/integration';
import PageContainer from '../../components/common/PageContainer';
import { useResource } from '../../hooks/useResource';
import english from '../../i18n/en/manual.md?raw';
import chinese from '../../i18n/zh-CN/manual.md?raw';
import '../../theme/fonts/manual.css';
import ManualSearch from './ManualSearch';
import IntegrationDocument, { ManualMarkdown } from './IntegrationDocument';

function Contents({ headings }: { headings: HTMLElement[] }) {
  const { t } = useTranslation('public');
  const [active, setActive] = useState('');
  const [expanded, setExpanded] = useState(false);
  useLayoutEffect(() => {
    const viewport = headings[0]?.closest('main');
    if (!viewport) return;
    const update = () => {
      const edge = viewport.getBoundingClientRect().top + parseFloat(getComputedStyle(viewport).scrollPaddingTop) + 32;
      const current = headings.filter((heading) => heading.getBoundingClientRect().top <= edge).at(-1);
      setActive(current?.id ?? '');
    };
    update();
    viewport.addEventListener('scroll', update, { passive: true });
    return () => viewport.removeEventListener('scroll', update);
  }, [headings]);

  return <Box component="nav" aria-labelledby="contents" sx={{
    gridArea: 'contents', alignSelf: 'start', position: { lg: 'sticky' }, top: 'calc(var(--page-title-height, 0px) + 16px)',
    maxHeight: { lg: 'calc(100dvh - 112px - var(--page-title-height, 0px))' }, overflow: 'auto',
    p: 2, borderRadius: 1, border: 1, borderColor: 'divider', bgcolor: 'background.paper',
  }}>
    <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 1 }}>
      <Typography component="h2" variant="subtitle2" id="contents" tabIndex={-1}>{t('manual.contents')}</Typography>
      <Button size="small" aria-controls="chapters" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}
        sx={{ display: { lg: 'none' } }}>
        {t(expanded ? 'manual.collapse' : 'manual.expand')}
      </Button>
    </Box>
    <Box id="chapters" sx={{
      display: 'grid', gridTemplateColumns: expanded ? '1fr' : { xs: '1fr 1fr', sm: 'repeat(3, 1fr)', lg: '1fr' },
      columnGap: 1, '& a::before': { display: 'none' },
    }}>
      {headings.map(({ id, tagName, textContent }) => {
        const chapter = tagName === 'H2';
        return <Link key={id} component={RouterLink} to={'#' + encodeURIComponent(id)} underline="hover"
          aria-current={active === id ? 'location' : undefined}
          sx={{
            display: { xs: chapter || expanded ? 'block' : 'none', lg: 'block' },
            color: active === id ? 'primary.main' : chapter ? 'text.primary' : 'text.secondary',
            fontSize: chapter ? '0.875rem' : '0.8125rem', fontWeight: chapter || active === id ? 600 : 400,
            width: '100%', borderLeft: 2, borderColor: active === id ? 'primary.main' : 'transparent',
            py: { xs: 0.75, lg: 0.4 }, pl: chapter ? 0.75 : 2, overflowWrap: 'anywhere',
            '&:hover': { color: 'primary.main', bgcolor: 'action.hover' },
          }}>{textContent}</Link>;
      })}
    </Box>
  </Box>;
}

export default function Manual() {
  const { t, i18n } = useTranslation(['public', 'navigation']);
  const manual = i18n.resolvedLanguage === 'en' ? english : chinese;
  const title = t('navigation:pages.manual');
  const guide = useResource(documents.guide.path, getDocument);
  const protocol = useResource(documents.protocol.path, getDocument);
  const article = useRef<HTMLElement>(null);
  const [headings, setHeadings] = useState<HTMLElement[]>([]);
  useLayoutEffect(() => {
    setHeadings(Array.from(article.current!.querySelectorAll<HTMLElement>('h2[id], h3[id]')));
  }, [guide.data, protocol.data, manual]);

  return <PageContainer title={title} titleTools={<ManualSearch article={article} headings={headings} />}
    breadcrumbs={[{ title }]} description={t('manual.introduction')}
    onRefresh={() => { guide.reload(); protocol.reload(); }}>
    <Box sx={{
      display: 'grid', gap: { xs: 2, lg: 4 }, alignItems: 'start',
      gridTemplateAreas: { xs: '"contents" "article"', lg: '"article contents"' },
      gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) 15rem' },
    }}>
      <Contents headings={headings} />
      <Box component="article" ref={article} sx={{
        gridArea: 'article', minWidth: 0, maxWidth: '50rem', overflowWrap: 'anywhere',
        '& h2, & h3': { scrollMarginTop: 16 },
        '& h2 a, & h3 a': {
          color: 'text.primary', fontWeight: 600, '&::before': { display: 'none' },
          '&:hover': { color: 'primary.main', textDecoration: 'underline' },
        },
        '& :target > a, & p a': { color: 'primary.main' },
        '& > h2:not(:first-of-type), & > section': { mt: 4, pt: 3, borderTop: 1, borderColor: 'divider' },
        '& h3': { mt: 2.5, mb: 1 },
        '& p, & li': { my: 1, lineHeight: 1.9 },
        '& ol, & ul': { pl: 3, my: 1 },
        '& li::marker': { color: 'primary.main', fontWeight: 600 },
        '& code': { bgcolor: 'action.hover', px: 0.5, borderRadius: 0.5 },
        '& pre': { p: 1.5, bgcolor: 'action.hover', borderRadius: 1 },
        '& th, & td': { verticalAlign: 'top' },
      }}>
        <ManualMarkdown text={manual} />
        <IntegrationDocument id="guide" query={guide} />
        <IntegrationDocument id="protocol" query={protocol} />
        <Link component={RouterLink} to="#contents" sx={{ display: 'inline-block', my: 3 }}>
          {t('manual.backToContents')}
        </Link>
      </Box>
    </Box>
  </PageContainer>;
}
