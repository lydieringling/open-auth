import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { BRAND_NAME } from '../config/brand';

export function useDocumentTitle(title?: string) {
  const { t } = useTranslation('common');
  useEffect(() => {
    const previous = document.title;
    document.title = title ? `${title} · ${BRAND_NAME}` : t('app.title', { brand: BRAND_NAME });
    return () => { document.title = previous; };
  }, [t, title]);
}
