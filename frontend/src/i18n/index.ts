import i18next from 'i18next';
import en from './locales/en.json';
import es from './locales/es.json';

export type SupportedLang = 'es' | 'en';

export const resources = {
  es: { translation: es },
  en: { translation: en },
} as const;

void i18next.init({
  lng: 'es',
  fallbackLng: 'es',
  resources,
  interpolation: {
    escapeValue: false, // DOM helpers use textContent, never raw HTML interpolation
  },
});

export function setLanguage(lang: string): void {
  const normalized: SupportedLang = lang === 'en' ? 'en' : 'es';
  void i18next.changeLanguage(normalized);
  if (typeof document !== 'undefined') {
    document.documentElement.lang = normalized;
  }
}

export function getLanguage(): SupportedLang {
  return i18next.language === 'en' ? 'en' : 'es';
}

export function t(key: string, params?: Record<string, string | number>): string {
  if (params) {
    return String(i18next.t(key, params));
  }
  return String(i18next.t(key));
}

export default i18next;
