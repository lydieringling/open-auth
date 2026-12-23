import { type RefObject, useLayoutEffect, useRef, useState } from 'react';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import SearchRounded from '@mui/icons-material/SearchRounded';
import CloseRounded from '@mui/icons-material/CloseRounded';
import KeyboardArrowDownRounded from '@mui/icons-material/KeyboardArrowDownRounded';
import KeyboardArrowUpRounded from '@mui/icons-material/KeyboardArrowUpRounded';
import { useTranslation } from 'react-i18next';
import './manualSearch.css';

// Search rendered blocks so inline code, links and emphasis can share a match.
function findMatches(article: HTMLElement, term: string) {
  const matches: Range[] = [];
  const pattern = new RegExp(term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu');
  const walker = document.createTreeWalker(article, NodeFilter.SHOW_TEXT);
  const blocks = new Map<Element, Text[]>();
  while (walker.nextNode()) {
    const node = walker.currentNode as Text;
    if (node.parentElement?.closest('[aria-hidden="true"]')) continue;
    const block = node.parentElement?.closest('h2,h3,p,li,td,th,pre,figcaption');
    if (!block || !node.length) continue;
    if (!blocks.has(block)) blocks.set(block, []);
    blocks.get(block)!.push(node);
  }
  for (const nodes of blocks.values()) {
    const text = nodes.map(node => node.data).join('');
    let offset = 0;
    let i = 0;
    for (const match of text.matchAll(pattern)) {
      const start = match.index;
      const end = start + match[0].length;
      while (offset + nodes[i].length <= start) offset += nodes[i++].length;
      const range = new Range();
      range.setStart(nodes[i], start - offset);
      while (offset + nodes[i].length < end) offset += nodes[i++].length;
      range.setEnd(nodes[i], end - offset);
      matches.push(range);
    }
  }
  return matches;
}

export default function ManualSearch({ article, headings }: {
  article: RefObject<HTMLElement | null>;
  headings: HTMLElement[];
}) {
  const { t } = useTranslation('public');
  const [query, setQuery] = useState('');
  const [index, setIndex] = useState(0);
  const [matches, setMatches] = useState<Range[]>([]);
  const input = useRef<HTMLInputElement>(null);
  const term = query.trim();
  useLayoutEffect(() => {
    const ranges = term && article.current ? findMatches(article.current, term) : [];
    setIndex(0);
    setMatches(ranges);
    if (!CSS.highlights || !ranges.length) return;
    const all = new Highlight();
    for (const range of ranges) all.add(range);
    CSS.highlights.set('manual-match', all);
    return () => { CSS.highlights.delete('manual-match'); };
  }, [article, headings, term]);

  useLayoutEffect(() => {
    const range = matches[index];
    const element = range?.startContainer.parentElement;
    if (!element?.isConnected || !range) return;
    if (CSS.highlights) {
      const active = new Highlight(range);
      active.priority = 1;
      CSS.highlights.set('manual-current', active);
    } else {
      window.getSelection()?.removeAllRanges();
      window.getSelection()?.addRange(range);
    }
    element.scrollIntoView({ block: 'center', inline: 'nearest' });
    const main = element.closest('main');
    if (main) {
      const rect = main.getBoundingClientRect();
      const top = parseFloat(getComputedStyle(main).scrollPaddingTop) || 0;
      main.scrollBy({ top: range.getBoundingClientRect().top - rect.top - (rect.height + top) / 2 });
    }
    return () => {
      CSS.highlights?.delete('manual-current');
      const selection = window.getSelection();
      if (selection?.rangeCount && selection.getRangeAt(0) === range) selection.removeAllRanges();
    };
  }, [matches, index]);

  function step(by: number) {
    if (matches.length) setIndex(i => (i + by + matches.length) % matches.length);
  }
  function clear() {
    setQuery('');
    input.current?.focus();
  }
  const controls = <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.25,
    '& button': { width: '2rem', height: '2rem', border: 0, bgcolor: 'transparent', '&:hover': { bgcolor: 'action.hover' } },
  }}>
    <Typography role="status" variant="caption" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>
      {term && (matches.length ? (index + 1) + ' / ' + matches.length : t('manual.noMatch'))}
    </Typography>
    {term && <>
      <IconButton size="small" disabled={!matches.length} aria-label={t('manual.previousMatch')} onClick={() => step(-1)}><KeyboardArrowUpRounded fontSize="small" /></IconButton>
      <IconButton size="small" disabled={!matches.length} aria-label={t('manual.nextMatch')} onClick={() => step(1)}><KeyboardArrowDownRounded fontSize="small" /></IconButton>
    </>}
    {query && <IconButton size="small" aria-label={t('manual.clearSearch')} onClick={clear}><CloseRounded fontSize="small" /></IconButton>}
  </Box>;

  return <Box role="search" sx={{
    position: 'relative', order: { xs: 1, sm: 0 }, width: { xs: '100%', sm: 'min(24rem, 60%)' },
    minWidth: 0, '@media print': { display: 'none' },
  }}>
    <TextField fullWidth size="small" label={t('manual.search')} inputRef={input} value={query}
      onChange={e => setQuery(e.target.value)}
      slotProps={{ input: { endAdornment: controls }, htmlInput: {
        onKeyDown: (e: React.KeyboardEvent<HTMLInputElement>) => {
          if (e.nativeEvent.isComposing) return;
          if (e.key === 'Enter') { e.preventDefault(); step(e.shiftKey ? -1 : 1); }
          if (e.key === 'Escape') clear();
        },
      } }}
      sx={{
        '& .MuiOutlinedInput-root': {
          height: { xs: '2.75rem', sm: '2.5rem' }, pl: '2.25rem', pr: 0.5, py: 0, mt: 0,
          border: 0, bgcolor: 'background.paper', '&.Mui-focused': { outline: 0 },
        },
        '& .MuiOutlinedInput-notchedOutline': { border: 1, borderColor: 'divider' },
        '& .MuiInputLabel-root': { fontSize: '0.875rem', lineHeight: '1.25rem', mb: 0 },
        '& .MuiInputLabel-root.MuiInputLabel-shrink': { transform: 'translate(14px, -7px) scale(0.75)' },
        '& .MuiInputLabel-root:not(.MuiInputLabel-shrink)': {
          transform: { xs: 'translate(2.25rem, 0.75rem)', sm: 'translate(2.25rem, 0.625rem)' },
        },
      }} />
    <SearchRounded color="action" fontSize="small" sx={{
      position: 'absolute', left: 10, top: '50%', transform: 'translateY(-50%)', pointerEvents: 'none',
    }} />
  </Box>;
}
