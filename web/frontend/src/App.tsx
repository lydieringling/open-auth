import { CacheProvider } from '@emotion/react';
import createCache from '@emotion/cache';
import CssBaseline from '@mui/material/CssBaseline';
import GlobalStyles from '@mui/material/GlobalStyles';
import { enUS, zhCN } from '@mui/material/locale';
import { useTranslation } from 'react-i18next';
import AppTheme from './theme/AppTheme';
import NotificationsProvider from './hooks/useNotifications/NotificationsProvider';
import DialogsProvider from './hooks/useDialogs/DialogsProvider';
import { pageMeta } from './config/pageMeta';
import { resolveLocale, type Locale } from './i18n/locales';
import AppRoutes from './router';

const materialLocales = { 'zh-CN': zhCN, en: enUS } satisfies Record<Locale, typeof zhCN>;
const nonce = pageMeta('csp-nonce');
const cache = createCache({ key: 'mui', nonce: nonce || undefined });

// The MUI provider creates its transition stylesheet directly in the document.
const themeDocument = nonce ? new Proxy(document, {
  get(target, property) {
    if (property === 'createElement') {
      return (tag: string, options?: ElementCreationOptions) => {
        const element = target.createElement(tag, options);
        if (tag === 'style') element.nonce = nonce;
        return element;
      };
    }
    const value = Reflect.get(target, property, target);
    return typeof value === 'function' ? value.bind(target) : value;
  },
}) : undefined;

export default function App() {
  const { i18n } = useTranslation();
  const locale = resolveLocale(i18n.resolvedLanguage);

  return (
    <CacheProvider value={cache}>
      <AppTheme documentNode={themeDocument} locale={materialLocales[locale]}>
        <CssBaseline enableColorScheme />
        <GlobalStyles styles={{
          'button, input, textarea, select': { fontFamily: 'inherit' },
          ':focus-visible': { outline: '2px solid var(--template-palette-primary-main)', outlineOffset: 2 },
          '@media (prefers-reduced-motion: reduce)': {
            '.MuiSkeleton-root, .MuiSkeleton-root::after': { animation: 'none' },
            '*, *::before, *::after': { scrollBehavior: 'auto !important', transitionDuration: '0.01ms !important' },
          },
        }} />
        <NotificationsProvider>
          <DialogsProvider>
            <AppRoutes />
          </DialogsProvider>
        </NotificationsProvider>
      </AppTheme>
    </CacheProvider>
  );
}
