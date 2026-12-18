export function setupEditorial() {
  const mega = document.querySelector<HTMLDetailsElement>('[data-mega]');
  if (mega) {
    const arts = [...mega.querySelectorAll<HTMLElement>('.mega-art')];
    mega.querySelectorAll<HTMLElement>('[data-mega-link]').forEach((link, i) => {
      const show = () => arts.forEach((art, j) => { art.hidden = i !== j; });
      link.addEventListener('focus', show);
      link.addEventListener('pointerenter', show);
    });
    document.addEventListener('pointerdown', e => {
      if (e.target instanceof Node && !mega.contains(e.target)) mega.open = false;
    });
    document.addEventListener('keydown', e => {
      if (e.key === 'Escape' && mega.open) {
        mega.open = false; mega.querySelector('summary')?.focus();
      }
    });
  }
  const selector = document.querySelector<HTMLFormElement>('[data-selector]');
  if (selector) {
    const steps = [...selector.querySelectorAll<HTMLElement>('[data-step]')];
    const next = selector.querySelector<HTMLButtonElement>('[data-next]');
    const prev = selector.querySelector<HTMLButtonElement>('[data-prev]');
    const counter = selector.querySelector<HTMLElement>('[data-step-counter]');
    const output = selector.querySelector<HTMLElement>('[data-recommendation]');
    const error = selector.querySelector<HTMLElement>('[data-selector-error]');
    const draft = selector.querySelector<HTMLAnchorElement>('[data-draft]');
    let step = 0;
    function sync(focus = false) {
      if (error) error.textContent = '';
      steps.forEach((el, i) => { el.hidden = step !== i; });
      if (counter) counter.textContent = `0${step + 1} / 03`;
      if (prev) prev.disabled = step === 0;
      if (next) next.textContent = step === 2 ? 'Показать результат' : 'Продолжить';
      if (focus) steps[step]?.querySelector<HTMLElement>('legend')?.focus();
    }
    prev?.addEventListener('click', () => { if (step) step--; if (output) output.hidden = true; sync(true); });
    selector.addEventListener('change', () => { if (error) error.textContent = ''; if (output) output.hidden = true; });
    selector.addEventListener('submit', (e) => {
      e.preventDefault();
      const selected = steps[step]?.querySelector<HTMLInputElement>('input:checked');
      if (!selected) {
        if (error) error.textContent = 'Выберите один из вариантов.';
        steps[step]?.querySelector<HTMLInputElement>('input')?.focus();
        return;
      }
      if (step < steps.length - 1) { step++; sync(true); return; }
      const data = new FormData(selector);
      const service = String(data.get('protection') ?? '');
      const when = String(data.get('format') ?? '');
      const audience = String(data.get('audience') ?? '');
      if (!service || !output || !draft) return;
      const url = new URL(draft.href);
      url.searchParams.set('text', `Здравствуйте! Интересует услуга «${service}». Обращаюсь: ${audience.toLowerCase()}. Формат: ${when.toLowerCase()}. Хочу обсудить условия.`);
      draft.href = url.href;
      const result = output.querySelector('[data-selected-service]');
      if (result) result.textContent = service;
      output.hidden = false;
      result instanceof HTMLElement && result.focus();
    });
    selector.hidden = false;
    selector.parentElement?.querySelector('[data-selector-fallback]')?.setAttribute('hidden','');
    sync();
  }
  for (const catalog of document.querySelectorAll<HTMLElement>('[data-service-catalog]')) {
    const toggles = [...catalog.querySelectorAll<HTMLButtonElement>('[data-catalog-toggle]')];
    const panels = [...catalog.querySelectorAll<HTMLElement>('[data-catalog-panel]')];
    if (!toggles.length) continue;
    const select = (i: number) => {
      toggles.forEach((button, j) => { button.setAttribute('aria-pressed', String(i === j)); });
      panels.forEach((panel, j) => { panel.hidden = i !== j; });
    };
    toggles.forEach((button, i) => {
      button.hidden = false;
      button.addEventListener('click', () => select(i));
      button.addEventListener('pointerenter', e => { if (e.pointerType === 'mouse') select(i); });
    });
    select(0);
  }
}
