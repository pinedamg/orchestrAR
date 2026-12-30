// Shared site controller: config links, theme toggle, copy buttons, dialogs & fallbacks.
import { SITE_CONFIG } from './funding-config.js';
import { initI18n } from './i18n.js';

const THEME_META_SELECTOR = 'meta[name="color-scheme"]';
const THEME_STORAGE_KEY = 'color-scheme';
const copyTimers = new WeakMap();
let lastAnnouncement = '';

export function bootSite({ dict, onReady } = {}) {
  hydrateConfigLinks();
  if (dict) initI18n(dict);
  initThemeToggle();
  initCopyButtons();
  initDialogFallbacks();
  initScrollFallbacks();
  initShowcaseTabs();
  if (onReady) onReady();
}

function hydrateConfigLinks() {
  const map = {
    repo: SITE_CONFIG.repoUrl,
    issues: SITE_CONFIG.issuesUrl,
    'good-first': SITE_CONFIG.goodFirstIssuesUrl,
    discussions: SITE_CONFIG.discussionsUrl,
    releases: SITE_CONFIG.releasesUrl,
    license: SITE_CONFIG.licenseUrl,
    sponsors: SITE_CONFIG.funding.githubSponsors.url,
    bmc: SITE_CONFIG.funding.buyMeACoffee.url,
    cafecito: SITE_CONFIG.funding.cafecito.url,
  };
  document.querySelectorAll('[data-config-href]').forEach((el) => {
    const key = el.getAttribute('data-config-href');
    if (key && map[key]) el.setAttribute('href', map[key]);
  });
}

function initThemeToggle() {
  const meta = document.querySelector(THEME_META_SELECTOR);
  if (!meta) return;

  const applyFromStorage = () => {
    try {
      meta.content = localStorage.getItem(THEME_STORAGE_KEY) ?? 'light dark';
    } catch {
      meta.content = 'light dark';
    }
  };

  window.addEventListener('storage', (e) => {
    if (e.key === THEME_STORAGE_KEY) applyFromStorage();
  });

  document.querySelectorAll('[data-theme-toggle]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const sysDark = matchMedia('(prefers-color-scheme: dark)').matches;
      const rendered = meta.content === 'dark' || meta.content === 'light'
        ? meta.content
        : (sysDark ? 'dark' : 'light');
      const target = rendered === 'dark' ? 'light' : 'dark';
      const matchesSys = (target === 'dark') === sysDark;
      try {
        if (matchesSys) {
          localStorage.removeItem(THEME_STORAGE_KEY);
          meta.content = 'light dark';
        } else {
          localStorage.setItem(THEME_STORAGE_KEY, target);
          meta.content = target;
        }
      } catch {
        meta.content = target;
      }
    });
  });
}

async function copyFromTarget(button, target) {
  const text = target.matches('input, textarea') ? target.value : target.innerText.trim();
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    reportCopy(button, true);
  } catch {
    const ok = legacyCopy(text);
    reportCopy(button, ok);
  }
}

function legacyCopy(text) {
  const prev = document.activeElement;
  const field = Object.assign(document.createElement('textarea'), { value: text });
  field.setAttribute('readonly', '');
  field.style.cssText = 'position:fixed;inset-block-start:0;opacity:0';
  document.body.append(field);
  field.select();
  try {
    return document.execCommand('copy');
  } catch {
    return false;
  } finally {
    field.remove();
    prev?.focus?.({ preventScroll: true });
  }
}

function reportCopy(button, ok) {
  const tip = button.nextElementSibling;
  clearTimeout(copyTimers.get(button));
  button.removeAttribute('data-copied');
  button.removeAttribute('data-failed');
  let msg = ok ? 'Copied' : 'Copy failed';
  if (msg === lastAnnouncement) msg += '\u00A0';
  lastAnnouncement = msg;
  if (tip) tip.textContent = '';
  void button.offsetWidth;
  button.setAttribute(ok ? 'data-copied' : 'data-failed', '');
  if (tip) requestAnimationFrame(() => { tip.textContent = msg; });
  copyTimers.set(button, setTimeout(() => {
    button.removeAttribute('data-copied');
    button.removeAttribute('data-failed');
    if (tip) tip.textContent = '';
  }, 2000));
}

function initCopyButtons() {
  if ('CommandEvent' in window) {
    document.addEventListener('command', (event) => {
      if (event.command === '--copy' && event.source && event.target) {
        copyFromTarget(event.source, event.target);
      }
    }, true);
  } else {
    document.addEventListener('click', (event) => {
      if (event.defaultPrevented) return;
      const btn = event.target.closest('button[command="--copy"]');
      if (!btn) return;
      const target = document.getElementById(btn.getAttribute('commandfor'));
      if (target) copyFromTarget(btn, target);
    });
  }
}

function initDialogFallbacks() {
  // Invoker Commands fallback for show-modal / close.
  if (!('commandForElement' in HTMLButtonElement.prototype)) {
    document.addEventListener('click', (event) => {
      const btn = event.target.closest('button[command="show-modal"], button[command="close"]');
      if (!btn) return;
      const dialog = document.getElementById(btn.getAttribute('commandfor'));
      if (!(dialog instanceof HTMLDialogElement)) return;
      if (btn.getAttribute('command') === 'show-modal' && !dialog.open) dialog.showModal();
      if (btn.getAttribute('command') === 'close' && dialog.open) dialog.close();
    });
  }

  // Fallback for <dialog closedby="any"> light dismiss in Safari.
  if (!('closedBy' in HTMLDialogElement.prototype)) {
    document.querySelectorAll('dialog[closedby="any"]').forEach((dialog) => {
      dialog.addEventListener('click', (event) => {
        if (event.target !== dialog) return;
        const rect = dialog.getBoundingClientRect();
        const inside = rect.top <= event.clientY && event.clientY <= rect.bottom
          && rect.left <= event.clientX && event.clientX <= rect.right;
        if (!inside) dialog.close();
      });
    });
  }
}

function initScrollFallbacks() {
  if (!matchMedia('(prefers-reduced-motion: no-preference)').matches) return;

  if (!CSS.supports('animation-timeline', 'scroll()')) {
    const bar = document.getElementById('scroll-progress');
    if (bar) {
      window.addEventListener('scroll', () => {
        const scrollable = Math.max(1, document.documentElement.scrollHeight - window.innerHeight);
        bar.style.transform = `scaleX(${Math.min(1, Math.max(0, window.scrollY / scrollable))})`;
      }, { passive: true });
    }
  }

  if (!CSS.supports('(animation-timeline: view()) and (animation-range: entry)')) {
    const items = document.querySelectorAll('.reveal');
    if (items.length && 'IntersectionObserver' in window) {
      const observer = new IntersectionObserver((entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-visible');
            observer.unobserve(entry.target);
          }
        }
      }, { threshold: 0.12 });
      items.forEach((el) => observer.observe(el));
    }
  }
}

function initShowcaseTabs() {
  const frame = document.querySelector('[data-showcase-img]');
  const caption = document.querySelector('[data-showcase-caption]');
  if (!frame || !caption) return;

  document.querySelectorAll('[data-showcase-tab]').forEach((tab) => {
    tab.addEventListener('click', () => {
      document.querySelectorAll('[data-showcase-tab]').forEach((t) => t.setAttribute('aria-selected', String(t === tab)));
      frame.setAttribute('src', tab.getAttribute('data-src'));
      frame.setAttribute('alt', tab.getAttribute('data-alt'));
      caption.textContent = tab.getAttribute('data-cap');
    });
  });
}
