// Lightweight client-side i18n helper (default EN, persists ES/EN choice).
const STORAGE_KEY = 'orchestrar-lang';

let currentLang = 'en';
let activeDict = null;

export function getLang() {
  return currentLang;
}

export function initI18n(dict) {
  activeDict = dict;
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (saved === 'es' || saved === 'en') {
      currentLang = saved;
    }
  } catch {
    // Ignore storage access errors in restricted browsing contexts.
  }
  applyTranslations(currentLang);
  document.querySelectorAll('[data-lang-toggle]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const next = currentLang === 'en' ? 'es' : 'en';
      setLang(next);
    });
  });
}

export function setLang(lang) {
  if (lang !== 'en' && lang !== 'es') return;
  currentLang = lang;
  try {
    localStorage.setItem(STORAGE_KEY, lang);
  } catch {
    // Ignore storage errors.
  }
  applyTranslations(lang);
  window.dispatchEvent(new CustomEvent('orchestrar:lang', { detail: { lang } }));
}

function applyTranslations(lang) {
  if (!activeDict) return;
  const table = activeDict[lang] || activeDict.en;
  document.documentElement.lang = lang;

  document.querySelectorAll('[data-i18n]').forEach((el) => {
    const key = el.getAttribute('data-i18n');
    if (key && Object.hasOwn(table, key)) {
      el.textContent = table[key];
    }
  });

  document.querySelectorAll('[data-i18n-placeholder]').forEach((el) => {
    const key = el.getAttribute('data-i18n-placeholder');
    if (key && Object.hasOwn(table, key)) {
      el.setAttribute('placeholder', table[key]);
    }
  });

  document.querySelectorAll('[data-i18n-aria]').forEach((el) => {
    const key = el.getAttribute('data-i18n-aria');
    if (key && Object.hasOwn(table, key)) {
      el.setAttribute('aria-label', table[key]);
    }
  });

  document.querySelectorAll('[data-lang-label]').forEach((el) => {
    el.textContent = lang === 'en' ? 'ES' : 'EN';
  });
}
