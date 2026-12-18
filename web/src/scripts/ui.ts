/*
 * ui.ts — взаимодействия: мобильное меню (#menu), диалог WhatsApp (#ask)
 * и форма заявки (#lead-dlg). Появление блоков и шапку ведёт main.ts.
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

/* ── заявка ────────────────────────────────────────── */

const MSG = {
  name: 'Укажите имя — не короче двух символов.',
  phone: 'Проверьте номер телефона: нужно от 9 до 15 цифр.',
  consent: 'Подтвердите согласие на обработку персональных данных.',
  service: 'Выберите услугу из списка.',
  bad: 'Проверьте данные заявки и попробуйте ещё раз.',
  sending: 'Отправляем заявку…',
  ok: 'Заявка отправлена. Агентство свяжется с вами по указанному номеру.',
  many: 'Слишком много попыток. Попробуйте позже или напишите в WhatsApp.',
  fail: 'Не удалось отправить заявку. Напишите в WhatsApp или позвоните.',
} as const;

const FIELD_MSG: Record<string, string> = {
  name: MSG.name,
  phone: MSG.phone,
  consent: MSG.consent,
  service: MSG.service,
};

function initLead(): void {
  const form = $<HTMLFormElement>('form[data-lead]');
  if (!form) return;
  const openBtns = $$<HTMLButtonElement>('[data-lead-open]');
  const dlg = form.closest('dialog');
  const status = $('[data-lead-status]', form);
  const submit = $<HTMLButtonElement>('[type="submit"]', form);
  const input = (n: string): HTMLInputElement | null => $<HTMLInputElement>(`input[name="${n}"]`, form);
  const name = input('name');
  const phone = input('phone');
  const consent = input('consent');
  const honeypot = input('website');
  const comment = $<HTMLInputElement | HTMLTextAreaElement>('[name="comment"]', form); // необязательное
  const service = $<HTMLSelectElement>('select[name="service"]', form);

  // Кнопки заявки показываются, только если сервер принимает заявки (есть база).
  // В astro dev и статическом превью эндпоинта нет — ошибки глотаем.
  if (openBtns.length && dlg) {
    fetch('/api/status', { cache: 'no-store' })
      .then((r) => (r.ok ? r.json() : null))
      .then((j: unknown) => {
        if (typeof j === 'object' && j !== null && 'requests' in j && j.requests === true) {
          for (const b of openBtns) b.hidden = false;
        }
      })
      .catch(() => {});
    for (const b of openBtns) {
      b.addEventListener('click', () => {
        if (service && b.dataset.service) service.value = b.dataset.service;
        if (!dlg.open) dlg.showModal();
        name?.focus();
      });
    }
  }

  const say = (msg: string, kind?: 'ok' | 'err'): void => {
    if (!status) return;
    status.textContent = msg;
    status.classList.toggle('ok', kind === 'ok');
    status.classList.toggle('err', kind === 'err');
  };
  const mark = (el: HTMLInputElement | HTMLSelectElement | null, bad: boolean): void => {
    if (bad) el?.setAttribute('aria-invalid', 'true');
    else el?.removeAttribute('aria-invalid');
  };
  const setBusy = (on: boolean): void => {
    if (!submit) return;
    submit.disabled = on;
    if (on) submit.setAttribute('aria-disabled', 'true');
    else submit.removeAttribute('aria-disabled');
  };

  form.addEventListener('input', (e) => {
    if (e.target instanceof HTMLInputElement || e.target instanceof HTMLSelectElement) mark(e.target, false);
  });

  let busy = false;
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (busy) return;

    const nm = name?.value.trim() ?? '';
    const ph = phone?.value.trim() ?? '';
    const digits = ph.replace(/\D/g, '').length;
    const checks: [HTMLInputElement | null, boolean, string][] = [
      [name, nm.length >= 2, MSG.name],
      [phone, /^\+?[^+]*$/.test(ph) && digits >= 9 && digits <= 15, MSG.phone], // «+» — только в начале
      [consent, consent?.checked === true, MSG.consent],
    ];
    for (const [el, ok] of checks) mark(el, !ok);
    const bad = checks.find(([, ok]) => !ok);
    if (bad) {
      bad[0]?.focus();
      say(bad[2], 'err');
      return;
    }

    busy = true;
    setBusy(true);
    say(MSG.sending);
    try {
      const res = await fetch('/api/requests', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          service: service?.value ?? '',
          params: {},
          name: nm,
          phone: ph,
          comment: comment?.value.trim() ?? '',
          consent: true,
          website: honeypot?.value ?? '',
        }),
      });
      if (res.status === 201) {
        say(MSG.ok, 'ok');
        form.reset();
      } else if (res.status === 429) {
        say(MSG.many, 'err');
      } else if (res.status === 400) {
        const j: unknown = await res.json().catch(() => null);
        const f = typeof j === 'object' && j !== null && 'field' in j && typeof j.field === 'string' ? j.field : '';
        const el = f === 'name' ? name : f === 'phone' ? phone : f === 'consent' ? consent : f === 'service' ? service : null;
        mark(el, true);
        el?.focus();
        say(Object.hasOwn(FIELD_MSG, f) ? FIELD_MSG[f] : MSG.bad, 'err');
      } else {
        say(MSG.fail, 'err');
      }
    } catch {
      say(MSG.fail, 'err');
    } finally {
      busy = false;
      setBusy(false);
    }
  });
}

/* ── вход ──────────────────────────────────────────── */

export function initUI(): void {
  initDialogs();
  initLead();
}
