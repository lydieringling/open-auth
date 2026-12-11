import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogContentText from '@mui/material/DialogContentText';
import DialogTitle from '@mui/material/DialogTitle';
import { useTranslation } from 'react-i18next';
import { useBeforeUnload, useBlocker } from 'react-router';

const DirtyContext = createContext<((change: number) => void) | undefined>(undefined);

export function useUnsavedChanges(dirty: boolean) {
  const update = useContext(DirtyContext);
  useEffect(() => {
    if (!dirty || !update) return;
    update(1);
    return () => update(-1);
  }, [dirty, update]);
}

function BeforeUnload() {
  useBeforeUnload(useCallback((event: BeforeUnloadEvent) => {
    event.preventDefault();
    event.returnValue = true;
  }, []));
  return null;
}

export function UnsavedChangesProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation('common');
  const [count, setCount] = useState(0);
  const update = useCallback((change: number) => setCount((value) => value + change), []);
  const blocker = useBlocker(({ currentLocation, nextLocation }) => count > 0 && (
    currentLocation.pathname !== nextLocation.pathname || currentLocation.search !== nextLocation.search
  ));
  return <DirtyContext.Provider value={update}>
    {count > 0 && <BeforeUnload />}
    {children}
    <Dialog open={blocker.state === 'blocked'} onClose={() => blocker.reset?.()} aria-labelledby="unsaved-title" aria-describedby="unsaved-detail">
      <DialogTitle id="unsaved-title">{t('feedback.unsavedTitle')}</DialogTitle>
      <DialogContent><DialogContentText id="unsaved-detail">{t('feedback.unsavedDetail')}</DialogContentText></DialogContent>
      <DialogActions>
        <Button autoFocus onClick={() => blocker.reset?.()}>{t('feedback.keepEditing')}</Button>
        <Button color="error" onClick={() => blocker.proceed?.()}>{t('feedback.discardChanges')}</Button>
      </DialogActions>
    </Dialog>
  </DirtyContext.Provider>;
}
