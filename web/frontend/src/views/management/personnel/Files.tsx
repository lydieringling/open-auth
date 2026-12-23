import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import CursorControls from '../../../components/common/CursorControls';
import { Resource } from '../../../components/common/Feedback';
import Field from '../../../components/forms/Field';
import { useDialogs } from '../../../hooks/useDialogs/useDialogs';
import type { PersonnelScope } from '../../../hooks/usePersonnelWorkspace';
import { downloadPersonnelFile, PersonnelInputError, usePersonnelPage, usePersonnelQuery, useScopeError, type PersonnelActions } from './api';
import { formText, usePersonnelLabel, type Fact, type FileRow } from './model';
import { DefinitionRows, SectionTitle } from './Presentation';

const accepted = '.pdf,.jpg,.jpeg,.png,.docx';
export const maxPersonnelRequestFiles = 20;

export function FileInput({ children, required = false, disabled = false }: { children: ReactNode; required?: boolean; disabled?: boolean }) {
  return <Stack component="label" spacing={0.75} sx={{ minWidth: 0, cursor: 'pointer' }}>
    <Typography variant="body2">{children}</Typography>
    <Box component="input" type="file" name="file" accept={accepted} required={required} disabled={disabled}
      sx={{ width: '100%', minWidth: 0, maxWidth: '100%', color: 'text.primary', typography: 'body2',
        border: 1, borderColor: 'divider', borderRadius: 1, p: 1,
        '&::file-selector-button': { font: 'inherit', color: 'text.primary', bgcolor: 'action.hover',
          border: 1, borderColor: 'divider', borderRadius: 0.5, px: 1, py: 0.75, marginInlineEnd: 1, cursor: 'pointer' },
      }} />
  </Stack>;
}

export function RequestFiles({ scope, requestId, refresh, actions, onPermissionLost }: {
  scope: PersonnelScope;
  requestId: string;
  refresh: number;
  actions: PersonnelActions;
  onPermissionLost: (error: unknown) => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const [open, setOpen] = useState(false);
  const query = usePersonnelQuery<FileRow[]>(scope, 'files', { request_id: requestId }, open, refresh);
  useScopeError(query.error, onPermissionLost);
  return <Stack spacing={1}>
    <Button variant="outlined" aria-expanded={open} sx={{ alignSelf: 'flex-start' }}
      onClick={() => setOpen(value => !value)}>{t(open ? 'files.hide' : 'files.look')}</Button>
    {open && <Resource query={query}>{files => files.length
      ? <Stack spacing={1}>
        {files.map(file => <Box key={file.file_id} sx={{ py: 1, borderBottom: 1, borderColor: 'divider', overflowWrap: 'anywhere' }}>
          <Typography sx={{ fontWeight: 600 }}>{file.name}</Typography>
          <Typography variant="body2" color="text.secondary">
            {label(file.category)} · {t('files.size', { count: file.size })} · {t('files.revision', { revision: file.revision })}
          </Typography>
          <Button disabled={actions.busy} onClick={() => void actions.run(async () => {
            await downloadPersonnelFile(scope, requestId, file.file_id, file.name);
          })}>{t('files.download', { name: file.name })}</Button>
        </Box>)}
      </Stack>
      : <Alert severity="info">{t('files.noFiles')}</Alert>}</Resource>}
  </Stack>;
}

export interface StagedMaterial {
  id: string;
  name: string;
  size: number;
  category: string;
  objectId?: string;
  meta: object;
}

export function StagedFiles({ base, changes, staged, onChange, actions, markDirty }: {
  base: object;
  changes: Fact[];
  staged: StagedMaterial[];
  onChange: (files: StagedMaterial[]) => void;
  actions: PersonnelActions;
  markDirty: () => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const dialogs = useDialogs();
  const [category, setCategory] = useState('basis');
  const [contract, setContract] = useState('');
  const form = useRef<HTMLFormElement>(null);
  const contracts = changes.filter(fact => fact.kind === 'contract' && !fact.void);
  const selectedCategory = category === 'contract' && !contracts.length ? 'basis' : category;
  const selectedContract = contracts.find(item => item.id === contract)?.id ?? contracts[0]?.id ?? '';
  const full = staged.length >= maxPersonnelRequestFiles;

  function stage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (full || actions.busy) return;
    const data = new FormData(event.currentTarget);
    const file = data.get('file');
    const category = formText(data, 'category');
    const objectId = category === 'contract' ? selectedContract : undefined;
    void actions.run(async () => {
      if (!(file instanceof File)) throw new PersonnelInputError('files.limit');
      if (category === 'contract' && !objectId) throw new PersonnelInputError('files.contractRequires');
      const meta = { ...base, category, object_id: objectId, name: file.name };
      const id = await actions.upload(file, meta);
      if (!staged.some(material => material.id === id)) onChange([...staged, { id, category, objectId, name: file.name, size: file.size, meta }]);
      if (form.current) {
        const input = form.current.elements.namedItem('file');
        if (input instanceof HTMLInputElement) input.value = '';
      }
    });
  }

  async function remove(material: StagedMaterial) {
    if (!await dialogs.confirm(t('files.removeConfirm', { name: material.name }), {
      title: t('files.remove'), okText: t('files.remove'), severity: 'warning',
    })) return;
    await actions.run(async () => {
      await actions.change('files/remove', { ...material.meta, file_id: material.id }, false);
      onChange(staged.filter(item => item.id !== material.id));
    });
  }

  return <Stack spacing={1.5}>
    <SectionTitle>{t('files.stageTitle')}</SectionTitle>
    <Typography variant="body2" color="text.secondary">{t('files.description')}</Typography>
    {full && <Alert severity="info">{t('files.requestFull', { limit: maxPersonnelRequestFiles })}</Alert>}
    <Stack component="form" ref={form} spacing={1.5} onSubmit={stage} onChange={markDirty}>
      <Field select name="category" label={t('files.category')} value={selectedCategory} onChange={event => setCategory(event.target.value)}>
        <MenuItem value="basis">{label('basis')}</MenuItem>
        <MenuItem value="sample">{label('sample')}</MenuItem>
        {contracts.length > 0 && <MenuItem value="contract">{label('contract')}</MenuItem>}
      </Field>
      {selectedCategory === 'contract' && <Field select required name="contract_object" label={t('files.contractObject')}
        value={selectedContract} onChange={event => setContract(event.target.value)}>
        {contracts.map(item => <MenuItem key={item.id} value={item.id}>{item.contract?.number}</MenuItem>)}
      </Field>}
      <FileInput required disabled={full}>{t('files.choose')}</FileInput>
      <Button type="submit" variant="outlined" sx={{ alignSelf: 'flex-start' }} disabled={full || actions.busy}>{t('files.upload')}</Button>
    </Stack>
    {staged.map(material => <Box key={material.id} sx={{ p: 1.5, border: 1, borderColor: 'divider', borderRadius: 1, overflowWrap: 'anywhere' }}>
      <Typography sx={{ fontWeight: 600 }}>{material.name} · {label('staged')}</Typography>
      <DefinitionRows rows={[
        { label: t('files.category'), value: label(material.category) },
        { label: t('files.sizeLabel'), value: t('files.size', { count: material.size }) },
      ]} />
      <Button color="error" disabled={actions.busy}
        aria-label={t('files.remove') + ' · ' + material.name} onClick={() => void remove(material)}>{t('files.remove')}</Button>
    </Box>)}
  </Stack>;
}

interface DraftFile {
  file_id: string;
  request_id: string;
  name: string;
  category: string;
  object_id?: string;
}

export function OtherDraftFiles({ scope, person, request, actions, onPermissionLost }: {
  scope: PersonnelScope;
  person: string;
  request: string;
  actions: PersonnelActions;
  onPermissionLost: (error: unknown) => void;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  const dialogs = useDialogs();
  const [open, setOpen] = useState(false);
  const query = usePersonnelPage<DraftFile>(scope, 'draft_files', { person_id: person, request_id: request }, open, 0);
  useScopeError(query.error, onPermissionLost);

  async function discard(file: DraftFile) {
    if (!await dialogs.confirm(t('files.removeConfirm', { name: file.name }), {
      title: t('files.remove'), okText: t('files.remove'), severity: 'warning',
    })) return;
    await actions.run(async () => {
      await actions.change('files/remove', { ...scope, person_id: person, request_id: file.request_id,
        file_id: file.file_id, category: file.category, object_id: file.object_id }, false);
      query.reload();
    });
  }

  return <Stack spacing={1} sx={{ mt: 2 }} ref={query.listStart}>
    <Button sx={{ alignSelf: 'flex-start' }} aria-expanded={open} onClick={() => setOpen(value => !value)}>
      {t('files.otherDrafts')}
    </Button>
    {open && <>
      <Resource query={query}>{({ data }) => data.length ? data.map(file =>
        <Stack key={file.file_id} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
          <Typography sx={{ flex: 1, overflowWrap: 'anywhere' }}>{file.name} · {label(file.category)} · #{file.request_id.slice(-8)}</Typography>
          <Button color="error" disabled={actions.busy} aria-label={t('files.remove') + ' · ' + file.name}
            onClick={() => void discard(file)}>{t('files.remove')}</Button>
        </Stack>) : <Typography variant="body2">{t('files.noFiles')}</Typography>}</Resource>
      <CursorControls {...query} />
    </>}
  </Stack>;
}
