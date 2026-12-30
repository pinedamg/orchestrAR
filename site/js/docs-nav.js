// Client-side search & IntersectionObserver scrollspy for Docs/Wiki.
export function initDocsNav() {
  const input = document.getElementById('wiki-search');
  const countEl = document.getElementById('wiki-search-count');
  const sections = [...document.querySelectorAll('.doc-section')];
  const tocLinks = [...document.querySelectorAll('.toc-list a[href^="#"]')];

  if (input && sections.length) {
    const filter = () => {
      const q = input.value.trim().toLowerCase();
      let shown = 0;
      for (const sec of sections) {
        const hit = !q || sec.textContent.toLowerCase().includes(q);
        sec.classList.toggle('is-hidden', !hit);
        const link = tocLinks.find((a) => a.getAttribute('href') === `#${sec.id}`);
        if (link) link.parentElement.hidden = !hit;
        if (hit) shown++;
      }
      if (countEl) {
        countEl.textContent = q ? `${shown} / ${sections.length} sections` : `${sections.length} sections`;
      }
    };
    input.addEventListener('input', filter);
    filter();

    window.addEventListener('keydown', (e) => {
      const tag = document.activeElement?.tagName;
      if ((e.key === '/' && tag !== 'INPUT' && tag !== 'TEXTAREA') || ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k')) {
        e.preventDefault();
        input.focus();
        input.select();
      }
      if (e.key === 'Escape' && document.activeElement === input && input.value) {
        input.value = '';
        filter();
      }
    });
  }

  if (tocLinks.length && 'IntersectionObserver' in window) {
    const byId = new Map(tocLinks.map((a) => [a.getAttribute('href').slice(1), a]));
    const setActive = (id) => {
      tocLinks.forEach((a) => a.classList.remove('is-active'));
      byId.get(id)?.classList.add('is-active');
    };
    const observer = new IntersectionObserver((entries) => {
      const visible = entries
        .filter((e) => e.isIntersecting)
        .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
      if (visible[0]?.target?.id) setActive(visible[0].target.id);
    }, { rootMargin: '-18% 0px -65% 0px', threshold: 0 });
    sections.forEach((s) => observer.observe(s));
    if (location.hash) setActive(location.hash.slice(1));
  }
}
