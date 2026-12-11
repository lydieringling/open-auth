import { useEffect } from 'react';
import CloseRounded from '@mui/icons-material/CloseRounded';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';
import { loginDestination } from '../../router/loginDestination';
import { useSession } from '../../router/session';

export default function SessionWarning() {
  const { deadline } = useSession();
  const { pathname, search } = useLocation();
  const { t } = useTranslation(['common', 'auth']);
  useEffect(deadline.presented, [deadline.presented]);
  if (!deadline.minutes) return null;
  const target = pathname.startsWith('/credentials/') ? '/account' : loginDestination(pathname, search);
  return <Alert severity="warning"
    action={<Stack direction="row" sx={{ alignItems: 'center' }}>
      <Button color="inherit" size="small" href={'/platform/login?reauth=true&return=' + encodeURIComponent(target)}>
        {t('auth:session.signInAgain')}
      </Button>
      <IconButton color="inherit" size="small" aria-label={t('actions.close')} onClick={deadline.dismiss}>
        <CloseRounded fontSize="small" />
      </IconButton>
    </Stack>}>
    {t('auth:session.deadline', { minutes: deadline.minutes })}
  </Alert>;
}
