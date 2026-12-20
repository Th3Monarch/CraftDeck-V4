import i18next from 'i18next';
import de from './locales/de.json';
import en from './locales/en.json';
import es from './locales/es.json';
import fr from './locales/fr.json';
import pt from './locales/pt.json';

export type SupportedLang = 'es' | 'en' | 'pt' | 'fr' | 'de';

const SUPPORTED: ReadonlySet<string> = new Set(['es', 'en', 'pt', 'fr', 'de']);

export function normalizeLanguage(lang: string | undefined): SupportedLang {
  const low = (lang || '').trim().toLowerCase().split(/[-_]/)[0];
  return (SUPPORTED.has(low) ? low : 'es') as SupportedLang;
}

export const resources = {
  es: { translation: es },
  en: { translation: en },
  pt: { translation: pt },
  fr: { translation: fr },
  de: { translation: de },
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
  const normalized = normalizeLanguage(lang);
  void i18next.changeLanguage(normalized);
  if (typeof document !== 'undefined') {
    document.documentElement.lang = normalized;
  }
}

export function getLanguage(): SupportedLang {
  return normalizeLanguage(i18next.language);
}

export function t(key: string, params?: Record<string, string | number>): string {
  if (params) {
    return String(i18next.t(key, params));
  }
  return String(i18next.t(key));
}

export default i18next;
