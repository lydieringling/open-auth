import { useId, useState } from 'react';
import MoreVertRounded from '@mui/icons-material/MoreVertRounded';
import IconButton from '@mui/material/IconButton';
import ListSubheader from '@mui/material/ListSubheader';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import { useColorScheme } from '@mui/material/styles';
import { useTranslation } from 'react-i18next';
import { selectLocale } from '../i18n';
import { localeOptions, resolveLocale } from '../i18n/locales';
import { useDutyItems } from './DutyMenu';

function MobileDutyOptions({ close }: { close: () => void }) {
  return useDutyItems(close);
}

export default function HeaderOptions({ duties }: { duties?: boolean }) {
  const { t, i18n } = useTranslation(['common', 'navigation']);
  const { mode, setMode } = useColorScheme();
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const id = useId();
  const close = () => setAnchor(null);
  const locale = resolveLocale(i18n.resolvedLanguage);
  return <>
    <IconButton size="small" aria-label={t('navigation:more')} aria-haspopup="menu" aria-expanded={Boolean(anchor)}
      aria-controls={anchor ? id : undefined} onClick={(event) => setAnchor(event.currentTarget)}>
      <MoreVertRounded />
    </IconButton>
    <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={close}
      anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}
      slotProps={{ list: { id, 'aria-label': t('navigation:more') } }}>
      <ListSubheader>{t('theme.label')}</ListSubheader>
      {(['system', 'light', 'dark'] as const).map((value) => (
        <MenuItem key={value} role="menuitemradio" selected={mode === value} aria-checked={mode === value}
          onClick={() => { setMode(value); close(); }}>{t(`theme.${value}`)}</MenuItem>
      ))}
      {localeOptions.length > 1 && <ListSubheader>{t('language.label')}</ListSubheader>}
      {localeOptions.length > 1 && localeOptions.map(({ id: value, name }) => (
        <MenuItem key={value} lang={value} role="menuitemradio" selected={locale === value} aria-checked={locale === value}
          onClick={() => { void selectLocale(value); close(); }}>{name}</MenuItem>
      ))}
      {duties && <MobileDutyOptions close={close} />}
    </Menu>
  </>;
}
