import assert from 'node:assert/strict';
import { mkdir, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { chromium } from 'playwright';

const require = createRequire(import.meta.url);
const axe = require.resolve('axe-core/axe.min.js');
const base = new URL(process.env.BASE_URL || 'http://127.0.0.1:3000');
assert.match(base.protocol, /^https?:$/i);
assert.ok(['127.0.0.1', 'localhost', '[::1]'].includes(base.hostname), 'Use an isolated loopback preview, never a deployed site.');
assert.equal(base.pathname, '/', 'BASE_URL should point to the preview origin, not a path.');
const out = resolve(process.env.QA_OUT || join(tmpdir(), 'sherif-browser-qa'));
const screenshot = process.argv.includes('--screenshots') || process.argv.includes('--capture-only');
const captureOnly = process.argv.includes('--capture-only');
const staticOnly = process.env.QA_STATIC_ONLY === '1';
const browser = await chromium.launch({
  headless: true,
  ...(process.env.CHROMIUM_PATH && { executablePath: process.env.CHROMIUM_PATH }),
  args: ['--no-sandbox'],
});
const pages = [
  { path: '/', id: 'home' },
  { path: '/services/', id: 'services' },
  { path: '/services/personal-security/', id: 'personal-security' },
  { path: '/services/property-security/', id: 'property-security' },
  { path: '/services/cash-in-transit/', id: 'cash-in-transit' },
  { path: '/about/', id: 'about' },
  { path: '/faq/', id: 'faq' },
  { path: '/contacts/', id: 'contacts' },
  { path: '/privacy/', id: 'privacy' },
  { path: '/__qa-nonexistent__/', id: '404', status: 404 },
];
const servicePaths = pages.slice(2, 5).map(({ path }) => path);
const desktop = { width: 1440, height: 900 };
const mobile = { width: 390, height: 844 };
const wa = 'https://wa.me/996709040444';
const reports = [];
const skips = [];
const counts = { responsive: 0, screenshots: 0, internalLinks: 0, axePages: 0 };
const diagnostics = { axe: [], layout: [], networks: [] };
const unique = items => [...new Set(items)];
const assertVisible = async (locator) => locator.waitFor({ state: 'visible' });
const assertHidden = async (locator) => locator.waitFor({ state: 'hidden' });
const defer = () => {
  let release;
  const wait = new Promise(resolve => { release = resolve; });
  return { wait, release };
};
const spans = (s, re) => String(s ?? '').match(re);
const checkUrl = (input, regex = /[а-яё]/i) => {
  const actual = new URL(input);
  assert.equal(new URL(actual.pathname, actual.origin).href, wa);
  assert.match(actual.searchParams.get('text') || '', regex);
};

await mkdir(out, { recursive: true });
if (screenshot) await mkdir(join(out, 'screenshots'), { recursive: true });

async function review(name, callback) {
  const started = Date.now();
  try {
    const result = await callback();
    reports.push({ name, ok: true, ms: Date.now() - started, ...(result ? { result } : {}) });
    console.log(`PASS ${name}${result ? ' — ' + result : ''}`);
  } catch (error) {
    reports.push({ name, ok: false, ms: Date.now() - started, error: String(error), stack: error?.stack });
    console.error(`FAIL ${name} — ${error?.message ?? error}`);
  }
}

async function open(options = {}) {
  const ctx = await browser.newContext({
    baseURL: base.origin,
    reducedMotion: 'reduce',
    viewport: desktop,
    serviceWorkers: 'block',
    ...options,
  });
  const egress = [];
  // Only this loopback instance may receive traffic. Even clicking WhatsApp is intercepted.
  await ctx.route('**/*', async route => {
    const dest = new URL(route.request().url());
    if (dest.origin === base.origin) {
      if (staticOnly && dest.pathname === '/api/status') return route.fulfill({ json: { requests: false } });
      return route.continue();
    }
    egress.push(dest.href);
    if (dest.origin === 'https://wa.me') return route.fulfill({ status: 200, contentType: 'text/plain', body: 'Изолированный тест черновика WhatsApp.' });
    return route.abort('blockedbyclient');
  });
  const p = await ctx.newPage();
  p.setDefaultTimeout(4000);
  p.setDefaultNavigationTimeout(12000);
  return { ctx, p, egress };
}

async function load(p, page) {
  const response = await p.goto(page.path, { waitUntil: 'load' });
  assert.equal(response?.status(), page.status ?? 200, `${page.path}: HTTP`);
  await assertVisible(p.locator('main h1').first());
  return response;
}

async function addPageDiagnostics(p) {
  const messages = [];
  p.on('pageerror', error => messages.push(`pageerror: ${error.message}`));
  p.on('console', m => {
    if (m.type() !== 'error') return;
    const at = m.location().url;
    if (spans(m.text(), /404/) && at.endsWith('/__qa-nonexistent__/')) return;
    messages.push(`console: ${m.text()} ${at}`);
  });
  p.on('response', response => {
    const type = response.request().resourceType();
    if (response.status() < 400 || type === 'document') return;
    messages.push(`resource: ${response.status()} ${response.url()}`);
  });
  await p.addInitScript(() => {
    window.__sherifQA = [];
    document.addEventListener('securitypolicyviolation', e => {
      window.__sherifQA.push(`${e.violatedDirective} : ${e.blockedURI}`);
    });
  });
  return messages;
}

async function finishScroll(p) {
  await p.evaluate(async () => {
    for (const img of document.images) if (img.loading === 'lazy') img.loading = 'eager';
    const fonts = document.fonts.ready;
    await Promise.race([
      Promise.all([fonts, ...[...document.images].filter(i => i.getClientRects().length).map(i => i.decode().catch(() => {}))]),
      new Promise(resolve => setTimeout(resolve, 3500)),
    ]);
    window.scrollTo(0, 0);
  });
}

async function capture() {
  for (const [label, viewport] of [['desktop', desktop], ['mobile', mobile]]) {
    const { ctx, p } = await open({ viewport, ...(label === 'mobile' ? { isMobile: true, hasTouch: true } : {}) });
    try {
      for (const page of pages) {
        try {
          await load(p, page);
          await finishScroll(p);
          await p.screenshot({ path: join(out, 'screenshots', `${label}-${page.id}.png`), fullPage: true, animations: 'disabled', timeout: 15000 });
          counts.screenshots++;
          if (page.id === 'home') await p.screenshot({ path: join(out, 'screenshots', `${label}-hero.png`), animations: 'disabled', timeout: 15000 });
        } catch (error) {
          diagnostics.networks.push({ page: page.path, screenshot: label, error: String(error) });
        }
      }
    } finally { await ctx.close(); }
  }
  assert.equal(counts.screenshots, 2 * pages.length, JSON.stringify(diagnostics.networks, null, 2));
  return `${counts.screenshots} full pages plus two hero close-ups in ${out}/screenshots`;
}

try {
  if (screenshot) await review('Desktop + mobile screenshots', capture);

  if (!captureOnly) {
    await review('Production routes, metadata, assets and links', async () => {
      const { ctx, p, egress } = await open();
      try {
        const messages = await addPageDiagnostics(p);
        const sameOrigin = new Set();
        const canonicalOrigins = [];
        const titles = [];
        const descriptions = [];
        const errors = [];
        const expected = new Map(pages.map(({ path, status }) => [path, status ?? 200]));
        for (const page of pages) {
          try {
            await load(p, page);
            assert.equal(await p.locator('html').getAttribute('lang'), 'ru');
            assert.equal(await p.locator('main h1').count(), 1, `${page.path}: single main heading`);
            const title = await p.title();
            const desc = await p.locator('head meta[name="description"]').getAttribute('content');
            assert.ok(title.length > 5 && (desc?.length ?? 0) > 15, `${page.path}: title / description`);
            if (!page.status) {
              titles.push(title);
              descriptions.push(desc);
              const canonical = new URL(await p.locator('link[rel="canonical"]').getAttribute('href'));
              canonicalOrigins.push(canonical.origin);
              assert.equal(canonical.protocol, 'https:', `${page.path}: HTTPS canonical`);
              assert.equal(canonical.pathname, page.path, `${page.path}: self canonical`);
              assert.ok(await p.locator('head meta[property="og:title"]').getAttribute('content'));
              assert.ok(await p.locator('head meta[property="og:description"]').getAttribute('content'));
              assert.equal(new URL(await p.locator('head meta[property="og:url"]').getAttribute('content')).pathname, page.path);
            }
            const attrs = await p.locator('a[href]').evaluateAll(all => all.map(a => ({
              raw: a.getAttribute('href'),
              href: a.href.baseVal ?? a.href,
              target: a.getAttribute('target'),
              rel: a.getAttribute('rel') ?? '',
            })));
            assert.ok(attrs.length > 0);
            for (const { raw, href, target, rel } of attrs) {
              const dest = new URL(href, base);
              if (raw === '' || raw === '#') errors.push(`${page.path}: placeholder link ${raw}`);
              if (dest.origin === base.origin) sameOrigin.add(dest.pathname + dest.search + dest.hash);
              if (target === '_blank' && !/\bnoopener\b/.test(rel)) errors.push(`${page.path}: missing noopener on ${href}`);
              if (/gorenje/i.test(href) || dest.protocol === 'javascript:') errors.push(`${page.path}: unrelated/unsafe link ${href}`);
              if (dest.hostname === 'wa.me') checkUrl(dest.href);
            }
            await finishScroll(p);
            const missing = await p.locator('img').evaluateAll(items =>
              items.filter(x => x.getClientRects().length && (!x.hasAttribute('alt') || (x.complete && x.naturalWidth === 0))).map(x => x.src),
            );
            if (missing.length) errors.push(`${page.path}: missing image or alt ${missing.join(', ')}`);
            const csp = await p.evaluate(() => window.__sherifQA);
            if (csp?.length) errors.push(`${page.path}: CSP ${csp.join(', ')}`);
          } catch (e) {
            errors.push(`${page.path}: ${e.message}`);
          }
        }
        for (const path of sameOrigin) {
          const dest = new URL(path, base);
          const r = await ctx.request.get(dest.href, { maxRedirects: 0 });
          if (r.status() !== (expected.get(dest.pathname) ?? 200)) errors.push(`Broken local link ${path}: ${r.status()}`);
          else if (dest.hash && dest.hash !== '#top') {
            // Parse the destination as HTML without executing its scripts.
            const html = await r.text();
            const id = decodeURIComponent(dest.hash.slice(1));
            const found = [...html.matchAll(/\sid=(?:"([^"]*)"|'([^']*)'|([^\s>]+))/gi)].some(m => (m[1] ?? m[2] ?? m[3]) === id);
            if (!found) errors.push(`Missing anchor target ${path}`);
          }
          counts.internalLinks++;
        }
        if (unique(titles).length !== pages.length - 1) errors.push('Missing or duplicate page titles');
        if (unique(descriptions).length !== pages.length - 1) errors.push('Missing or duplicate meta descriptions');
        if (unique(canonicalOrigins).length !== 1) errors.push('Canonical pages use different origins');
        if (egress.length) errors.push('Unexpected external asset traffic: ' + unique(egress).join(', '));
        diagnostics.networks.push(...unique(messages));
        errors.push(...unique(messages));
        assert.deepEqual(unique(errors), [], '\n' + unique(errors).join('\n'));
        return `${pages.length} pages incl. 404, ${counts.internalLinks} unique same-site link targets`;
      } finally { await ctx.close(); }
    });

    await review('Responsive grid at all requested widths and landscape', async () => {
      const widths = [320, 360, 375, 390, 430, 768, 1024, 1280, 1440, 1920, 2560];
      const sizes = [...widths.map(width => ({ width, height: width < 768 ? 812 : 960 })), { width: 844, height: 390 }];
      const { ctx, p } = await open();
      try {
        for (const page of pages) {
          await load(p, page);
          for (const size of sizes) {
            await p.setViewportSize(size);
            const issue = await p.evaluate(async () => {
              // A resize command can update innerWidth before the next committed media-query layout.
              await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
              await document.fonts.ready;
              const html = document.documentElement;
              const h1 = document.querySelector('h1');
              const box = h1?.getBoundingClientRect();
              const parts = [html.scrollWidth, document.body.scrollWidth];
              if (Math.max(...parts) - innerWidth > 1) return `horizontal overflow ${Math.max(...parts) - innerWidth}px`;
              if (!box || box.left < -1 || box.right > innerWidth + 1 || h1.scrollWidth - h1.clientWidth > 2) {
                return 'heading clipped or outside viewport';
              }
              return null;
            });
            if (issue) diagnostics.layout.push({ page: page.path, viewport: size, issue });
            counts.responsive++;
          }
        }
        assert.deepEqual(diagnostics.layout, [], JSON.stringify(diagnostics.layout, null, 2));
        return `${counts.responsive} page/viewport combinations`;
      } finally { await ctx.close(); }
    });

    await review('Desktop mega menu with keyboard and changing preview', async () => {
      const { ctx, p } = await open();
      try {
        await load(p, pages[0]);
        const mega = p.locator('[data-mega]');
        const summary = mega.locator('summary');
        await summary.focus();
        await p.keyboard.press('Enter');
        assert.equal(await mega.evaluate(el => el.open), true);
        for (let i = 0; i < servicePaths.length; i++) {
          const link = mega.locator(`[data-mega-link="${i}"]`);
          await assertVisible(link);
          assert.equal(await link.getAttribute('href'), servicePaths[i]);
          await link.hover();
          const art = mega.locator('.mega-art');
          assert.equal(await art.count(), 3);
          await assertVisible(art.nth(i));
          for (let j = 0; j < 3; j++) if (i !== j) await assertHidden(art.nth(j));
          await link.focus();
        }
        await p.keyboard.press('Escape');
        assert.equal(await mega.evaluate(el => el.open), false);
        assert.equal(await summary.evaluate(el => document.activeElement === el), true);
        await summary.press('Enter');
        await Promise.all([p.waitForURL(`**${servicePaths[0]}`), mega.locator('[data-mega-link="0"]').press('Enter')]);
        await p.goBack({ waitUntil: 'load' });
        await assertVisible(p.locator('main h1'));
        const afterBack = p.locator('[data-mega]');
        if (await afterBack.evaluate(el => el.open)) await afterBack.locator('summary').press('Enter');
        await afterBack.locator('summary').press('Enter');
        assert.equal(await afterBack.evaluate(el => el.open), true);
      } finally { await ctx.close(); }
    });

    await review('Touch navigation and service catalogue', async () => {
      const { ctx, p } = await open({ viewport: mobile, isMobile: true, hasTouch: true });
      try {
        await load(p, pages[0]);
        const burger = p.locator('button[aria-controls="menu"]');
        const dialog = p.locator('#menu');
        await burger.tap();
        await assertVisible(dialog);
        assert.equal(await burger.getAttribute('aria-expanded'), 'true');
        await p.keyboard.press('Escape');
        await assertHidden(dialog);
        await p.waitForFunction(() => document.querySelector('button[aria-controls="menu"]').getAttribute('aria-expanded') === 'false');
        await burger.tap();
        await Promise.all([p.waitForURL('**/about/'), dialog.locator('nav a[href="/about/"]').tap()]);
        assert.equal(new URL(p.url()).pathname, '/about/');
        await load(p, pages[0]);
        const catalog = p.locator('[data-service-catalog]');
        const buttons = catalog.locator('[data-catalog-toggle]');
        for (let i = 0; i < servicePaths.length; i++) {
          const btn = buttons.nth(i);
          await btn.tap();
          const panel = p.locator(`#${await btn.getAttribute('aria-controls')}`);
          await assertVisible(panel.locator(`a[href="${servicePaths[i]}"]`));
          assert.equal(await btn.getAttribute('aria-pressed'), 'true');
          assert.equal(await catalog.locator('[data-catalog-toggle]:visible').count(), 3);
          assert.equal(await catalog.locator('[data-catalog-panel]:visible').count(), 1);
        }
      } finally { await ctx.close(); }
    });

    await review('Service index preview, audience filters and individual enquiries', async () => {
      const { ctx, p } = await open({ viewport: mobile, isMobile: true, hasTouch: true });
      try {
        await load(p, pages.find(x => x.id === 'services'));
        const slugs = pages.slice(2, 5).map(x => x.id);
        for (const slug of slugs) {
          const preview = p.locator(`[data-preview-control="${slug}"]`);
          await preview.tap();
          assert.equal(await preview.getAttribute('aria-pressed'), 'true');
          await assertVisible(p.locator(`[data-preview-pane="${slug}"]`));
          assert.equal(await p.locator('[data-preview-pane]:visible').count(), 1);
        }
        const financial = p.locator('main details').filter({ hasText: 'Для финансовой организации' }).first();
        await financial.locator('summary').tap();
        await assertVisible(financial.locator('a[href="/services/cash-in-transit/"]'));
        for (const [i, service] of pages.slice(2, 5).entries()) {
          await load(p, service);
          const question = p.locator('main details').first();
          const initiallyOpen = await question.evaluate(el => el.open);
          await question.locator('summary').tap();
          assert.equal(await question.evaluate(el => el.open), !initiallyOpen);
          const contactLink = p.locator('main a[href^="https://wa.me/"]').first();
          assert.ok(await contactLink.count(), `${service.path}: missing external draft link`);
          checkUrl(await contactLink.getAttribute('href'), [/сопровождени|личн.*охран/i, /объект|имуществ/i, /инкассаци/i][i]);
        }
      } finally { await ctx.close(); }
    });

    await review('Three-step selector, back navigation, protected WhatsApp handoff', async () => {
      const { ctx, p, egress } = await open({ viewport: mobile, isMobile: true, hasTouch: true });
      try {
        await load(p, pages[0]);
        const selector = p.locator('form[data-selector]');
        await assertVisible(selector);
        const [step1, step2, step3] = [0, 1, 2].map(i => selector.locator('[data-step]').nth(i));
        const next = selector.locator('[data-next]');
        const back = selector.locator('[data-prev]');
        const result = selector.locator('[data-recommendation]');
        await assertVisible(step1);
        assert.equal(await back.isDisabled(), true);
        await next.click(); // a required choice; should focus radio without skipping
        await assertVisible(step1);
        await step1.locator('input').nth(1).check();
        await next.click();
        await assertVisible(step2);
        await back.click();
        await assertVisible(step1);
        assert.equal(await step1.locator('input').nth(1).isChecked(), true);
        await next.click();
        await step2.locator('input').nth(1).check();
        await next.click();
        await assertVisible(step3);
        await step3.locator('input').nth(1).check();
        await next.click();
        await assertVisible(result);
        assert.match(await result.innerText(), /Охрана имущества/i);
        const draft = result.locator('[data-draft]');
        checkUrl(await draft.getAttribute('href'), /Охрана имущества.*организации.*регулярное/i);
        const popupPromise = p.waitForEvent('popup');
        await draft.click();
        const popup = await popupPromise;
        await popup.waitForLoadState('load');
        checkUrl(popup.url(), /Охрана имущества/i);
        assert.equal(egress.length, 1, 'Only requested draft navigation was intercepted');
        await popup.close();
      } finally { await ctx.close(); }
    });

    await review('FAQ keyboard disclosure, CTA modal and contact links', async () => {
      const { ctx, p } = await open();
      try {
        await load(p, pages.find(x => x.id === 'faq'));
        const summary = p.locator('main details summary').first();
        const item = p.locator('main details').first();
        const before = await item.evaluate(el => el.open);
        await summary.press('Space');
        assert.equal(await item.evaluate(el => el.open), !before);
        await summary.press('Enter');
        assert.equal(await item.evaluate(el => el.open), before);
        await load(p, pages[0]);
        const offer = p.locator('main a[data-offer]').first();
        await offer.click();
        await assertVisible(p.locator('#ask'));
        checkUrl(await p.locator('[data-ask-go]').getAttribute('href'));
        await p.keyboard.press('Escape');
        await assertHidden(p.locator('#ask'));
        await load(p, pages.find(x => x.id === 'contacts'));
        for (const href of ['tel:+996709040444', 'tel:+996556494916', 'mailto:vip.sherifplus@mail.ru']) {
          assert.ok(await p.locator(`main a[href="${href}"]`).count(), href);
        }
      } finally { await ctx.close(); }
    });

    await review('Inline form validation, loading, failure and server-confirmed success', async () => {
      const { ctx, p, egress } = await open();
      const release = defer();
      try {
        let calls = 0;
        let last = null;
        await ctx.route(`${base.origin}/api/status`, route => route.fulfill({ json: { requests: true } }));
        await ctx.route(`${base.origin}/api/requests`, async route => {
          if (route.request().method() !== 'POST') return route.abort();
          calls++;
          last = route.request().postDataJSON();
          if (calls === 1) {
            await release.wait;
            return route.fulfill({ status: 503, json: { error: 'unavailable' } });
          }
          return route.fulfill({ status: 201, json: calls === 2 ? { ok: true } : { ok: true, id: 54321 } });
        });
        await load(p, pages.find(x => x.id === 'contacts'));
        const form = p.locator('main form[data-contact-form]');
        const field = name => form.locator(`[name="${name}"]`);
        const button = form.locator('[type="submit"]');
        const status = p.locator('main [data-contact-status]');
        await assertVisible(field('name'));
        await field('name').fill('QA — изолированный тест');
        await field('phone').fill('+996000000000');
        const choices = await field('service').locator('option').evaluateAll(all => all.map(el => el.value));
        assert.ok(choices.includes('Личная охрана'), 'Selectable confirmed service');
        await field('service').selectOption('Личная охрана');
        await button.click();
        assert.equal(calls, 0, 'Missing consent must not send');
        assert.equal(await field('consent').getAttribute('aria-invalid'), 'true');
        assert.doesNotMatch(await status.innerText(), /заявка (принята|отправлена)/i);
        await field('consent').check();
        await field('phone').fill('123');
        await button.click();
        assert.equal(calls, 0, 'Invalid phone must not send');
        assert.equal(await field('phone').getAttribute('aria-invalid'), 'true');
        await field('phone').fill('+996000000000');
        if (await field('comment').count()) await field('comment').fill('QA, не связываться');
        await button.click();
        try {
          await p.waitForFunction(() => document.querySelector('form[data-contact-form]').getAttribute('aria-busy') === 'true');
          assert.doesNotMatch(await status.innerText(), /заявка отправлена/i);
        } finally { release.release(); }
        await p.waitForFunction(() => !document.querySelector('form[data-contact-form]').hasAttribute('aria-busy'));
        assert.equal(calls, 1);
        assert.equal(last?.service, 'Личная охрана');
        assert.equal(last?.consent, true);
        assert.doesNotMatch(await status.innerText(), /заявка отправлена/i);
        assert.match(await status.innerText(), /WhatsApp|не удалось|попробуйте/i);
        await button.click();
        await p.waitForFunction(() => document.querySelector('[data-contact-status]').dataset.state === 'error');
        assert.equal(calls, 2);
        assert.doesNotMatch(await status.innerText(), /заявка (принята|отправлена)/i, 'Without a persisted ID, 201 must not appear as success');
        await button.click();
        await p.waitForFunction(() => document.querySelector('[data-contact-status]').dataset.state === 'success');
        assert.equal(calls, 3);
        assert.deepEqual(egress, []);
        return 'isolated API mocks, no real request sent';
      } finally {
        release.release();
        await ctx.close();
      }
    });

    await review('Unavailable API yields an editable WhatsApp draft, no fake receipt', async () => {
      const { ctx, p, egress } = await open();
      try {
        let posted = 0;
        await ctx.route(`${base.origin}/api/status`, route => route.fulfill({ json: { requests: false } }));
        await ctx.route(`${base.origin}/api/requests`, route => { posted++; return route.abort(); });
        await load(p, pages.find(x => x.id === 'contacts'));
        const form = p.locator('main form[data-contact-form]');
        await assertHidden(form.locator('[name="phone"]'));
        const service = form.locator('[name="service"]');
        await assertVisible(service);
        await service.selectOption('Охрана имущества');
        await form.locator('[type="submit"]').click();
        const link = p.locator('main [data-contact-draft-link]');
        await assertVisible(link);
        checkUrl(await link.getAttribute('href'), /охрана имущества/i);
        assert.equal(posted, 0);
        assert.deepEqual(egress, []);
      } finally { await ctx.close(); }
    });

    await review('Reduced motion, static content and no-JavaScript fallbacks', async () => {
      let { ctx, p } = await open({ reducedMotion: 'reduce' });
      try {
        await load(p, pages[0]);
        assert.equal(await p.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), true);
        const target = p.locator('[data-selector]');
        await target.scrollIntoViewIfNeeded();
        await assertVisible(target);
        const continuous = await p.evaluate(() => document.getAnimations().filter(a => a.effect?.getComputedTiming().iterations === Infinity).length);
        assert.equal(continuous, 0, 'No perpetual animations in reduced motion');
        const skip = p.locator('a.skip[href="#main"]');
        await Promise.all([p.waitForURL(/#main$/), skip.press('Enter')]);
        await p.waitForFunction(() => document.activeElement?.id === 'main');
      } finally { await ctx.close(); }
      ({ ctx, p } = await open({ javaScriptEnabled: false, viewport: mobile, isMobile: true, hasTouch: true }));
      try {
        await load(p, pages[0]);
        await assertVisible(p.locator('[data-selector-fallback]'));
        assert.equal(await p.locator('[data-catalog-panel]:visible').count(), 3);
        checkUrl(await p.locator('main a[data-offer]').first().getAttribute('href'));
        const faq = p.locator('main details').filter({ hasText: 'Как заказать охранные услуги?' }).first();
        await faq.locator('summary').click();
        assert.equal(await faq.getAttribute('open'), '');
        await assertVisible(faq.locator('p').first());
      } finally { await ctx.close(); }
    });

    await review('Default motion: compact header, scroll effect, narrow layout and repeat navigation', async () => {
      const { ctx, p } = await open({ reducedMotion: 'no-preference' });
      try {
        for (const width of [320, 844]) {
          await p.setViewportSize({ width, height: width === 844 ? 390 : 812 });
          await load(p, pages[0]);
          const overflow = await p.evaluate(async () => {
            await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
            await document.fonts.ready;
            return Math.max(document.documentElement.scrollWidth, document.body.scrollWidth) - innerWidth;
          });
          assert.ok(overflow <= 1, `${width}px default motion overflow: ${overflow}px`);
        }
        await p.setViewportSize(desktop);
        await load(p, pages[0]);
        const initialBar = await p.locator('.hdr').boundingBox();
        await p.locator('#principles').evaluate(section => {
          const top = scrollY + section.getBoundingClientRect().top - innerHeight * .65;
          scrollTo({ top, behavior: 'instant' });
        });
        await p.waitForFunction(() => document.querySelector('.hdr').classList.contains('is-scrolled'));
        await p.waitForFunction(height => document.querySelector('.hdr').getBoundingClientRect().height < height, initialBar?.height);
        const model = p.locator('sherif-signature [data-sig-model]');
        await assertVisible(model);
        await p.waitForFunction(() => Boolean(document.querySelector('[data-sig-model]').style.getPropertyValue('--sig-spread')));
        const opening = await model.evaluate(el => Number(el.style.getPropertyValue('--sig-spread')));
        await p.evaluate(() => scrollBy({ top: innerHeight * .62, behavior: 'instant' }));
        await p.waitForFunction(before => Math.abs(Number(document.querySelector('[data-sig-model]').style.getPropertyValue('--sig-spread')) - before) > 0.02, opening);
        await p.emulateMedia({ reducedMotion: 'reduce' });
        await p.waitForFunction(() => !document.querySelector('[data-sig-model]').style.getPropertyValue('--sig-spread'));
        await p.emulateMedia({ reducedMotion: 'no-preference' });
        const toServices = p.locator('main a[href="/services/"]').first();
        await Promise.all([p.waitForURL('**/services/'), toServices.click()]);
        await p.goBack({ waitUntil: 'load' });
        await assertVisible(p.locator('main h1'));
        assert.equal(await p.locator('[data-sig-principle]').count(), 4);
        await p.locator('#principles').scrollIntoViewIfNeeded();
        await p.waitForFunction(() => Boolean(document.querySelector('[data-sig-model]').style.getPropertyValue('--sig-spread')));
      } finally { await ctx.close(); }
    });

    await review('Axe WCAG 2.2 AA on desktop and mobile', async () => {
      for (const viewport of [desktop, mobile]) {
        const { ctx, p } = await open({ viewport });
        try {
          await p.addInitScript({ path: axe });
          for (const page of pages) {
            await load(p, page);
            await p.evaluate(() => document.fonts.ready);
            const violations = await p.evaluate(async () => {
              const { violations } = await window.axe.run(document, { runOnly: { type: 'tag', values: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22a', 'wcag22aa'] } });
              return violations.map(v => ({ id: v.id, impact: v.impact, nodes: v.nodes.map(n => ({ target: n.target, failure: n.failureSummary })) }));
            });
            if (violations.length) diagnostics.axe.push({ width: viewport.width, page: page.path, violations });
            counts.axePages++;
          }
        } finally { await ctx.close(); }
      }
      assert.equal(diagnostics.axe.length, 0, diagnostics.axe.map(({ width, page, violations }) => `${width} ${page}: ${violations.map(v => `${v.id} ×${v.nodes.length} (${v.nodes[0]?.target.join(' ')})`).join('; ')}`).join('\n'));
      return `${counts.axePages} page/device combinations; automated checks only`;
    });

    if (process.env.QA_REAL_FORM === '1') {
      await review('Browser enquiry saved by real Go/PostgreSQL in an isolated test database', async () => {
        assert.equal(process.env.QA_EXPECT_DATABASE, '1', 'Use only a disposable, notification-free local database');
        const { ctx, p } = await open();
        try {
          await load(p, pages.find(x => x.id === 'contacts'));
          const form = p.locator('main form[data-contact-form]');
          await form.locator('[name="name"]').fill('QA — тестовая запись');
          await form.locator('[name="phone"]').fill('+996000000000');
          await form.locator('[name="service"]').selectOption('Личная охрана');
          await form.locator('[name="comment"]').fill('Изолированная проверка браузера. Не связываться.');
          await form.locator('[name="consent"]').check();
          const responsePromise = p.waitForResponse(r => r.url() === `${base.origin}/api/requests` && r.request().method() === 'POST');
          await form.locator('[type="submit"]').click();
          const response = await responsePromise;
          assert.equal(response.status(), 201);
          const result = await response.json();
          assert.equal(result.ok, true);
          assert.ok(Number.isSafeInteger(result.id) && result.id > 0);
          await p.waitForFunction(() => document.querySelector('[data-contact-status]').dataset.state === 'success');
          return 'real stored ID and visible receipt; no external delivery';
        } finally { await ctx.close(); }
      });
    }

    if (staticOnly) {
      skips.push('Go middleware, legacy 301s and database-free status; static preview requested.');
    } else {
      await review('Go health, preview protections and legacy URLs', async () => {
        const { ctx } = await open();
        try {
          const response = await ctx.request.get('/');
          assert.equal(response.status(), 200);
          assert.equal(response.headers()['x-content-type-options'], 'nosniff');
          const health = await ctx.request.get('/healthz');
          assert.equal(await health.text(), 'ok');
          const robots = await ctx.request.get('/robots.txt');
          assert.equal(robots.status(), 200);
          if (process.env.PREVIEW_MODE !== 'false') {
            assert.match(await robots.text(), /^Disallow: \/$/m);
            assert.match(response.headers()['x-robots-tag'] || '', /noindex/);
          }
          const status = await ctx.request.get('/api/status');
          assert.equal(status.status(), 200);
          assert.equal((await status.json()).requests, process.env.QA_EXPECT_DATABASE === '1');
          const sitemap = await ctx.request.get('/sitemap.xml');
          assert.equal(sitemap.status(), 200);
          const locs = [...(await sitemap.text()).matchAll(/<loc>([^<]+)<\/loc>/g)].map(m => new URL(m[1]));
          assert.deepEqual(locs.map(u => u.pathname).sort(), pages.filter(page => !page.status).map(page => page.path).sort());
          for (const [i, slug] of ['lichnaya-ohrana', 'ohrana-imushchestva', 'inkassaciya'].entries()) {
            for (const slash of ['', '/']) {
              const old = await ctx.request.get(`/uslugi/${slug}${slash}?ref=qa`, { maxRedirects: 0 });
              assert.equal(old.status(), 301);
              const dest = new URL(old.headers().location, base);
              assert.equal(dest.origin, base.origin);
              assert.equal(dest.pathname, servicePaths[i]);
              assert.equal(dest.search, '?ref=qa');
            }
          }
        } finally { await ctx.close(); }
      });
    }
  }
} finally {
  const version = browser.version();
  await browser.close();
  const failed = reports.filter(r => !r.ok);
  await writeFile(join(out, 'report.json'), JSON.stringify({ origin: base.origin, browser: version, date: new Date().toISOString(), counts, reports, skips, diagnostics }, null, 2));
  console.log(`\n${reports.length - failed.length}/${reports.length} groups passed; ${skips.length} skipped; report ${join(out, 'report.json')}`);
  process.exitCode = failed.length ? 1 : 0;
}
