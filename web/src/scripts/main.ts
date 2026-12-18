/*
 * main.ts — спокойное поведение страницы:
 *  · мягкое появление блоков при прокрутке (один раз);
 *  · тень у шапки после начала прокрутки;
 *  · подсветка пункта меню текущего раздела.
 * Прокрутка нативная, якоря — CSS (scroll-behavior и scroll-padding-top).
 * Взаимодействия (диалоги, форма) — в ui.ts.
 */
import { initUI } from './ui';

const root = document.documentElement;

/** Задержки из data-d → CSS-переменная --d (CSSOM, без inline-стилей в разметке). */
function applyDelays() {
  for (const el of document.querySelectorAll<HTMLElement>('[data-d]')) {
    const d = Number.parseFloat(el.dataset.d ?? '');
    if (Number.isFinite(d) && d > 0) el.style.setProperty('--d', `${d}s`);
  }
}

function initReveals() {
  const items = [...document.querySelectorAll<HTMLElement>('[data-reveal]')];
  if (!items.length) return;
  if (!('IntersectionObserver' in window)) {
    for (const el of items) el.classList.add('in');
    return;
  }
  const io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (!e.isIntersecting) continue;
        e.target.classList.add('in');
        io.unobserve(e.target);
      }
    },
    { rootMargin: '0px 0px -6% 0px', threshold: 0.08 },
  );
  for (const el of items) io.observe(el);
}

function initHeader() {
  const hdr = document.querySelector<HTMLElement>('.hdr');
  if (!hdr) return;
  let queued = false;
  const update = () => {
    queued = false;
    hdr.classList.toggle('is-scrolled', scrollY > 8);
  };
  addEventListener(
    'scroll',
    () => {
      if (!queued) {
        queued = true;
        requestAnimationFrame(update);
      }
    },
    { passive: true },
  );
  update();
}

/** На главной подсвечиваем пункт меню раздела, который сейчас в середине экрана. */
function initNavState() {
  const links = [...document.querySelectorAll<HTMLAnchorElement>('.nav a')].filter((a) => {
    const u = new URL(a.href);
    return u.pathname === location.pathname && u.hash.length > 1;
  });
  if (!links.length || !('IntersectionObserver' in window)) return;
  const byId = new Map(links.map((a) => [decodeURIComponent(new URL(a.href).hash.slice(1)), a]));
  const visible = new Set<string>();
  const sync = () => {
    let current = '';
    for (const id of byId.keys()) if (visible.has(id)) current = id; // последний видимый в порядке меню
    for (const [id, a] of byId) {
      if (id === current) a.setAttribute('aria-current', 'location');
      else a.removeAttribute('aria-current');
    }
  };
  const io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (e.isIntersecting) visible.add(e.target.id);
        else visible.delete(e.target.id);
      }
      sync();
    },
    { rootMargin: '-45% 0px -50% 0px' },
  );
  for (const id of byId.keys()) {
    const el = document.getElementById(id);
    if (el) io.observe(el);
  }
}

export function boot() {
  root.classList.add('js');
  applyDelays();
  initReveals();
  initHeader();
  initNavState();
  initUI();
}
