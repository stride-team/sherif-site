import { initUI } from './ui';

export function boot() {
  document.documentElement.classList.add('js');
  const header = document.querySelector<HTMLElement>('.hdr');
  if (header) {
    let queued = false;
    const update = () => {
      queued = false;
      header.classList.toggle('is-scrolled', scrollY > 8);
    };
    addEventListener('scroll', () => {
      if (!queued) {
        queued = true;
        requestAnimationFrame(update);
      }
    }, { passive: true });
    update();
  }
  initUI();
}
