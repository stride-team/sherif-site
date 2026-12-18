/** Signature motion is decorative; leave the complete figure and text usable without JS. */
const motionQuery = '(prefers-reduced-motion: no-preference) and (min-width: 58rem) and (pointer: fine)';
const clamp = (n: number) => Math.min(1, Math.max(0, n));
const number = (n: number) => String(n + 1).padStart(2, '0');

class SherifSignature extends HTMLElement {
  #dispose?: () => void;

  connectedCallback() {
    if (this.#dispose) return;
    const model = this.querySelector<HTMLElement>('[data-sig-model]');
    const counter = this.querySelector<HTMLElement>('[data-sig-index]');
    const rows = Array.from(this.querySelectorAll<HTMLElement>('[data-sig-principle]'));
    if (!model || !counter || rows.length === 0) return;

    const preference = window.matchMedia(motionQuery);
    let visible = !('IntersectionObserver' in window);
    let listeners: AbortController | undefined;
    let frame = 0;
    let emphasized = -1;
    const variables = ['--sig-spread', '--sig-yaw', '--sig-pitch', '--sig-roll'];

    const update = () => {
      frame = 0;
      if (!listeners) return;
      const bounds = this.getBoundingClientRect();
      const height = Math.max(window.innerHeight, 1);
      const progress = clamp((height * .83 - bounds.top) / (bounds.height + height * .38));
      const open = Math.sin(Math.PI * progress);

      let next = 0;
      let nearest = Number.POSITIVE_INFINITY;
      rows.forEach((row, index) => {
        const rect = row.getBoundingClientRect();
        const distance = Math.abs(rect.top + rect.height / 2 - height * .55);
        if (distance < nearest) {
          nearest = distance;
          next = index;
        }
      });

      // Read geometry before setting styles; writes affect transforms only.
      model.style.setProperty('--sig-spread', (.19 + .67 * open).toFixed(3));
      model.style.setProperty('--sig-yaw', `${(-22 + 35 * progress).toFixed(2)}deg`);
      model.style.setProperty('--sig-pitch', `${(9 - 12 * open).toFixed(2)}deg`);
      model.style.setProperty('--sig-roll', `${(-6 + 10 * progress).toFixed(2)}deg`);
      if (emphasized !== next) {
        rows[emphasized]?.removeAttribute('data-emphasis');
        rows[next]?.setAttribute('data-emphasis', '');
        emphasized = next;
        counter.textContent = `${number(next)} / 04`;
      }
    };

    const schedule = () => {
      if (frame === 0) frame = window.requestAnimationFrame(update);
    };
    const stop = () => {
      listeners?.abort();
      listeners = undefined;
      if (frame !== 0) window.cancelAnimationFrame(frame);
      frame = 0;
    };
    const reset = () => {
      for (const key of variables) model.style.removeProperty(key);
      rows[emphasized]?.removeAttribute('data-emphasis');
      emphasized = -1;
      counter.textContent = 'Четыре слоя';
    };
    const sync = () => {
      if (!preference.matches) {
        stop();
        reset();
      } else if (!visible) {
        stop();
      } else {
        if (!listeners) {
          listeners = new AbortController();
          window.addEventListener('scroll', schedule, { passive: true, signal: listeners.signal });
          window.addEventListener('resize', schedule, { signal: listeners.signal });
        }
        schedule();
      }
    };

    const observer = 'IntersectionObserver' in window
      ? new IntersectionObserver(([entry]) => {
          visible = entry?.isIntersecting ?? false;
          sync();
        })
      : undefined;
    observer?.observe(this);
    preference.addEventListener('change', sync);
    sync();

    this.#dispose = () => {
      observer?.disconnect();
      preference.removeEventListener('change', sync);
      stop();
      reset();
      this.#dispose = undefined;
    };
  }

  disconnectedCallback() {
    this.#dispose?.();
  }
}

export function registerSignature() {
  if (!customElements.get('sherif-signature')) {
    customElements.define('sherif-signature', SherifSignature);
  }
}
