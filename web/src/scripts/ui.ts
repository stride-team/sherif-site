/*
 * ui.ts — мобильное меню (#menu) и диалог черновика WhatsApp (#ask).
 * Фон при открытом диалоге не прокручивается: body:has(dialog[open]) в CSS.
 * CSP: только textContent / setAttribute / CSSOM, без innerHTML и inline-стилей.
 */

/* ── утилиты ───────────────────────────────────────── */

const $ = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T | null =>
  root.querySelector<T>(sel);

const $$ = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T[] => [
  ...root.querySelectorAll<T>(sel),
];

const closestEl = <T extends Element = HTMLElement>(t: EventTarget | null, sel: string): T | null =>
  t instanceof Element ? t.closest<T>(sel) : null;

const dialog = (id: string): HTMLDialogElement | null => {
  const d = document.getElementById(id);
  return d instanceof HTMLDialogElement ? d : null;
};

/** Обычный клик основной кнопкой без модификаторов (иначе — нативное поведение ссылки). */
const plainClick = (e: MouseEvent): boolean =>
  !e.defaultPrevented && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;

/* ── диалоги и меню ────────────────────────────────── */

function initDialogs(): void {
  const ask = dialog('ask');
  const menu = dialog('menu');

  // Крестик закрывает любой диалог; клик по подложке — любой, кроме полноэкранного меню.
  for (const d of $$<HTMLDialogElement>('dialog')) {
    d.addEventListener('click', (e) => {
      if (closestEl(e.target, '.x')) {
        d.close();
        return;
      }
      if (e.target !== d || d === menu) return;
      const r = d.getBoundingClientRect();
      if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) d.close();
    });
  }

  // Меню: бургер открывает, любая ссылка внутри закрывает и ведёт дальше.
  const burger = $<HTMLButtonElement>('.burger');
  if (menu && burger) {
    burger.addEventListener('click', () => {
      menu.showModal();
      burger.setAttribute('aria-expanded', 'true');
    });
    menu.addEventListener('close', () => burger.setAttribute('aria-expanded', 'false'));
    menu.addEventListener('click', (e) => {
      if (closestEl(e.target, 'a')) menu.close();
    });
  }

  // Ссылки data-offer открывают #ask с готовым текстом; без диалога — обычный переход на wa.me.
  if (!ask) return;
  const askMsg = $('.ask-msg', ask);
  const askGo = $('[data-ask-go]', ask);
  document.addEventListener('click', (e) => {
    if (!plainClick(e)) return;
    const offer = closestEl<HTMLAnchorElement>(e.target, 'a[data-offer]');
    if (!offer) return;
    e.preventDefault();
    const msg = offer.dataset.msg ?? '';
    if (askMsg) askMsg.textContent = msg;
    askGo?.setAttribute('href', offer.href);
    if (menu?.open) menu.close();
    if (!ask.open) ask.showModal();
  });
}

export function initUI(): void {
  initDialogs();
}
