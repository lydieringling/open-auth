import { useId } from 'react';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';

interface Step {
  id: string;
  label: string;
  decision: boolean;
  branches: Branch[];
}

interface Branch {
  label?: string;
  step: Step;
}

interface Flowchart {
  title: string;
  root: Step;
}

// The manual uses a small, top-down subset of Mermaid: accTitle, quoted
// rectangular or decision nodes, and directed (optionally labelled) edges.
// Restrict layout to rooted trees so the same Markdown can also be rendered
// by Mermaid elsewhere. Unrecognized diagrams keep their original code block.
export function parseFlowchart(text: string): Flowchart | undefined {
  const [header, ...lines] = text.trim().split(/\r?\n/).map(line => line.trim()).filter(Boolean);
  if (header !== 'flowchart TD') return;
  const steps = new Map<string, Step>();
  const edges: { from: string; to: string; label?: string }[] = [];
  let title = '';

  for (const line of lines) {
    if (line.startsWith('accTitle:')) {
      title = line.slice('accTitle:'.length).trim();
      continue;
    }
    const node = /^(\w+)(?:\["([^"]+)"\]|\{"([^"]+)"\})$/.exec(line);
    if (node) {
      const [, id, rect, decision] = node;
      if (steps.has(id)) return;
      steps.set(id, { id, label: rect ?? decision, decision: Boolean(decision), branches: [] });
      continue;
    }
    const edge = /^(\w+)\s+-->(?:\|([^|]+)\|)?\s+(\w+)$/.exec(line);
    if (!edge) return;
    const [, from, label, to] = edge;
    edges.push({ from, to, label });
  }

  if (!title || steps.size === 0 || steps.size > 32 || edges.length !== steps.size - 1) return;
  const destinations = new Set<string>();
  for (const { from, to, label } of edges) {
    const parent = steps.get(from);
    const step = steps.get(to);
    if (!parent || !step || destinations.has(to)) return;
    destinations.add(to);
    parent.branches.push({ label, step });
  }

  const root = [...steps.values()].find(step => !destinations.has(step.id));
  if (!root) return;
  const visited = new Set<Step>();
  function check(step: Step): boolean {
    if (visited.has(step)) return false;
    visited.add(step);
    return step.branches.every(branch => check(branch.step));
  }
  if (!check(root) || visited.size !== steps.size) return;
  return { title, root };
}

function FlowStep({ step, incoming }: { step: Step; incoming?: Branch }) {
  return <li>
    {incoming && <span className="flow-arrow">
      {incoming.label && <span>{incoming.label}</span>}
      <span aria-hidden="true">↓</span>
    </span>}
    <div className="flow-step" data-decision={step.decision || undefined}>{step.label}</div>
    {step.branches.length > 0 && <ul role="list" className={step.branches.length > 1 ? 'flow-branches' : undefined}>
      {step.branches.map(branch => <FlowStep key={branch.step.id} step={branch.step} incoming={branch} />)}
    </ul>}
  </li>;
}

export default function ManualFlowchart({ chart }: { chart: Flowchart }) {
  const captionId = useId();
  return <Box component="figure" aria-labelledby={captionId} className="manual-flowchart" sx={{
    mx: 0, my: 2, p: { xs: 1.5, sm: 2 }, minWidth: 0,
    border: 1, borderColor: 'divider', borderRadius: 1, bgcolor: 'background.paper',
    '& ul[role="list"]': { display: 'flex', flexWrap: 'wrap', justifyContent: 'center', alignItems: 'flex-start', gap: 1, m: 0, p: 0, listStyle: 'none' },
    '& ul[role="list"] > li': { m: 0, flex: '1 1 11rem', minWidth: 0, overflowWrap: 'anywhere', textAlign: 'center', lineHeight: 1.55 },
    '& .flow-step': { mx: 'auto', px: 1.5, py: 1, maxWidth: '28rem', border: 1, borderColor: 'divider', borderRadius: 1, bgcolor: 'background.default', fontSize: '0.875rem' },
    '& .flow-step[data-decision]': { borderColor: 'primary.main', borderWidth: 2, fontWeight: 600, borderRadius: 2 },
    '& .flow-arrow': { display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', pt: 0.5, pb: 0.25, color: 'text.secondary', fontSize: '0.75rem' },
    '& .flow-arrow > [aria-hidden="true"]': { lineHeight: 1, fontSize: '1.1rem', color: 'primary.main' },
    '& ul.flow-branches': { mt: 2, pt: 1, borderTop: 1, borderColor: 'divider', position: 'relative' },
    '& ul.flow-branches::before': { content: '""', bgcolor: 'divider', position: 'absolute', width: '1px', height: 16, top: -17, left: '50%' },
    '& ul.flow-branches > li': { px: 1, pb: 1, border: 1, borderColor: 'divider', borderRadius: 1, borderInlineStartWidth: 3 },
    '& ul.flow-branches > li > .flow-arrow': { fontWeight: 600, color: 'text.primary' },
  }}>
    <Typography component="figcaption" id={captionId} variant="subtitle2" sx={{ mb: 1.5 }}>{chart.title}</Typography>
    <ul role="list"><FlowStep step={chart.root} /></ul>
  </Box>;
}
