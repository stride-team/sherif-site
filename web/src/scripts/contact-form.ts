type Mode = 'direct' | 'draft';
type State = 'success' | 'error' | 'busy' | 'info';

const messages: Record<string, string> = {
  name: 'Укажите имя: от 2 до 80 символов.',
  phone: 'Укажите номер телефона: от 9 до 15 цифр.',
  service: 'Выберите направление из списка.',
  comment: 'Сократите комментарий до 300 символов.',
  consent: 'Отметьте согласие на обработку данных.',
};

/** Only sends to the same-origin Go server. A draft never calls the lead API. */
class ContactEnquiry extends HTMLElement {
  #life?: AbortController;

  connectedCallback(): void {
    if (this.#life) return;
    this.#life = new AbortController();
    void this.#boot(this.#life.signal);
  }

  disconnectedCallback(): void {
    this.#life?.abort();
    this.#life = undefined;
  }

  async #boot(signal: AbortSignal): Promise<void> {
    const form = this.querySelector<HTMLFormElement>('[data-contact-form]');
    const status = this.querySelector<HTMLElement>('[data-contact-status]');
    const modeNote = this.querySelector<HTMLElement>('[data-contact-mode]');
    const loading = this.querySelector<HTMLElement>('[data-contact-loading]');
    const submit = this.querySelector<HTMLButtonElement>('[data-contact-submit]');
    const submitCopy = submit?.querySelector('span');
    const draft = this.querySelector<HTMLElement>('[data-contact-draft]');
    const draftText = this.querySelector<HTMLElement>('[data-contact-draft-text]');
    const draftLink = this.querySelector<HTMLAnchorElement>('[data-contact-draft-link]');
    const select = form?.querySelector<HTMLSelectElement>('select[name="service"]');
    if (!form || !submit || !submitCopy || !select || !status || !draft || !draftText || !draftLink) return;
    const enquiryForm = form;
    const actionButton = submit;
    const actionLabel = submitCopy;
    const statusLine = status;
    const draftBox = draft;
    const draftCopy = draftText;
    const link = draftLink;
    const serviceInput = select;
    const direct = [...form.querySelectorAll<HTMLElement>('[data-direct-fields]')];
    let mode: Mode = 'draft';
    let busy = false;

    const say = (copy: string, state: State) => {
      statusLine.textContent = copy;
      statusLine.dataset.state = state;
    };
    const field = (name: string) => {
      const control = enquiryForm.elements.namedItem(name);
      return control instanceof HTMLInputElement || control instanceof HTMLTextAreaElement || control instanceof HTMLSelectElement ? control : null;
    };
    const value = (name: string) => field(name)?.value.trim() ?? '';
    const invalidate = (name: string) => {
      const control = field(name);
      if (control && !control.disabled) {
        control.setAttribute('aria-invalid', 'true');
        control.focus();
      }
      say(messages[name] ?? 'Проверьте данные и попробуйте ещё раз.', 'error');
    };
    const serviceSlug = new URLSearchParams(location.search).get('service');
    if (serviceSlug && !serviceInput.value) {
      const option = [...serviceInput.options].find((entry) => entry.dataset.serviceSlug === serviceSlug);
      if (option) serviceInput.value = option.value;
    }
    const showMode = (selectedMode: Mode) => {
      mode = selectedMode;
      const enabled = mode === 'direct';
      for (const region of direct) {
        region.hidden = !enabled;
        for (const control of region.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>('input,textarea')) control.disabled = !enabled;
      }
      actionLabel.textContent = enabled ? 'Отправить заявку' : 'Сформировать черновик';
      if (modeNote) modeNote.textContent = enabled
        ? 'Оставьте свои контакты, чтобы агентство могло ответить по вашей задаче.'
        : 'Форма обратного звонка недоступна. Подготовьте короткое сообщение и отправьте его сами в WhatsApp.';
      if (loading) loading.hidden = true;
      enquiryForm.hidden = false;
    };

    let result: Mode = 'draft';
    if (loading) loading.hidden = false;
    try {
      const { response, data } = await request('/api/status', { cache: 'no-store' }, signal, 3600);
      if (response.ok && hasTrue(data, 'requests')) result = 'direct';
    } catch {
      // Static preview, offline server, or unavailable DB: only a user-sent draft.
    }
    if (signal.aborted) return;
    enquiryForm.querySelectorAll<HTMLElement>('[aria-invalid=true]').forEach((el) => el.removeAttribute('aria-invalid'));
    enquiryForm.removeAttribute('aria-busy');
    actionButton.removeAttribute('aria-disabled');
    draftBox.hidden = true;
    statusLine.textContent = '';
    showMode(result);

    enquiryForm.addEventListener('input', (event) => {
      if (event.target instanceof HTMLElement) event.target.removeAttribute('aria-invalid');
    }, { signal });
    serviceInput.addEventListener('change', () => {
      if (!draftBox.hidden) {
        draftBox.hidden = true;
        say('', 'info');
      }
    }, { signal });
    enquiryForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (busy) return;
      for (const invalid of enquiryForm.querySelectorAll<HTMLElement>('[aria-invalid=true]')) invalid.removeAttribute('aria-invalid');
      const service = serviceInput.value;
      if (!service || ![...serviceInput.options].some((option) => option.value === service && !option.disabled)) {
        invalidate('service');
        return;
      }
      if (mode === 'draft') {
        const selected = service === 'Другое' ? 'консультация по охране' : service.toLowerCase();
        const copy = `Здравствуйте! Меня интересует ${selected}. Подскажите, когда можно обсудить задачу?`;
        const target = new URL(this.dataset.draftBase ?? link.href);
        target.searchParams.set('text', copy);
        draftCopy.textContent = copy;
        link.href = target.href;
        draftBox.hidden = false;
        say('Черновик готов. Сообщение ещё не отправлено.', 'info');
        link.focus();
        return;
      }

      const name = value('name').replace(/\s+/gu, ' ');
      const phone = value('phone');
      const comment = value('comment');
      const consent = field('consent');
      if ([...name].length < 2 || [...name].length > 80) { invalidate('name'); return; }
      const digits = phone.replace(/[^0-9]/g, '');
      if (digits.length < 9 || digits.length > 15 || !/^\+?[0-9()\s-]+$/.test(phone)) { invalidate('phone'); return; }
      if ([...comment].length > 300) { invalidate('comment'); return; }
      if (!(consent instanceof HTMLInputElement) || !consent.checked) { invalidate('consent'); return; }

      busy = true;
      enquiryForm.setAttribute('aria-busy', 'true');
      actionButton.setAttribute('aria-disabled', 'true');
      actionLabel.textContent = 'Отправляем…';
      // The button reports progress even if assistive tech defers the busy form's live region.
      say('Отправляем заявку…', 'busy');
      try {
        const { response, data } = await request('/api/requests', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ name, phone, service, comment, consent: true, website: value('website') }),
        }, signal, 11500);
        if (signal.aborted) return;
        if (response.status === 201 && hasTrue(data, 'ok') && containsID(data)) {
          enquiryForm.reset();
          say('Заявка принята. Агентство сможет связаться с вами по указанному номеру.', 'success');
        } else if (response.status === 400 && data && typeof data === 'object' && 'field' in data && typeof data.field === 'string') {
          invalidate(data.field);
        } else if (response.status === 429) {
          say('Слишком много попыток. Попробуйте позже, позвоните или напишите в WhatsApp.', 'error');
        } else {
          say('Не удалось подтвердить получение заявки. Для надёжности позвоните или напишите в WhatsApp.', 'error');
        }
      } catch {
        if (!signal.aborted) say('Не удалось подтвердить получение заявки. Для надёжности позвоните или напишите в WhatsApp.', 'error');
      } finally {
        if (!signal.aborted) {
          busy = false;
          enquiryForm.removeAttribute('aria-busy');
          actionButton.removeAttribute('aria-disabled');
          actionLabel.textContent = 'Отправить заявку';
        }
      }
    }, { signal });
  }
}

function hasTrue(value: unknown, key: string): boolean {
  return value !== null && typeof value === 'object' && key in value && (value as Record<string, unknown>)[key] === true;
}

function containsID(value: unknown): boolean {
  return value !== null && typeof value === 'object' && 'id' in value && typeof value.id === 'number' && Number.isSafeInteger(value.id) && value.id > 0;
}

async function request(path: string, init: RequestInit, life: AbortSignal, timeout: number): Promise<{ response: Response; data: unknown }> {
  const controller = new AbortController();
  const abort = () => controller.abort();
  if (life.aborted) abort();
  life.addEventListener('abort', abort, { once: true });
  const timer = window.setTimeout(abort, timeout);
  try {
    const response = await fetch(path, { ...init, signal: controller.signal });
    const data: unknown = await response.json().catch(() => null);
    return { response, data };
  } finally {
    life.removeEventListener('abort', abort);
    window.clearTimeout(timer);
  }
}

if (!customElements.get('sherif-enquiry')) customElements.define('sherif-enquiry', ContactEnquiry);
