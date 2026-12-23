// Runs a page script (pixelgo.js, the Pursae Analytics counter or the order attribution script) against a
// minimal DOM stub and prints what it did as JSON.
// usage: node forms_harness.js forms|attribution <script file> [JSON cases]
const fs = require('fs');
const [, , mode, file, arg] = process.argv;
const src = fs.readFileSync(file, 'utf8');

function page(opts) {
  const L = { doc: {}, win: {} }, jar = new Map(Object.entries(opts.cookies || {})), out = { sent: [], observers: [] };
  let now = 1e12, timers = [];
  const on = (m) => (t, f) => { (m[t] = m[t] || []).push(f); };
  const off = (m) => (t, f) => { m[t] = (m[t] || []).filter((x) => x !== f); };
  const cfg = { v: 1, rest: '', map: {}, consent: { require: false, cookie: 'x', cats: {} }, platforms: {}, general: { form: true, comment: true }, scroll: [], time: [],
    downloads: [], woo: {}, attr: { enabled: false, days: 1 }, events: [], page: {}, custom: [] };
  const document = {
    title: '', referrer: opts.referrer || '', readyState: 'complete', visibilityState: 'visible', documentElement: {},
    get cookie() { return [...jar].map(([k, v]) => k + '=' + v).join('; '); },
    set cookie(s) { const [kv, ...rest] = s.split('; '); const i = kv.indexOf('='); if (rest.some((r) => r === 'Max-Age=0')) jar.delete(kv.slice(0, i)); else jar.set(kv.slice(0, i), kv.slice(i + 1)); },
    querySelectorAll: (sel) => (sel.startsWith('script#pixelgo-config') ? [{ textContent: JSON.stringify(cfg) }] : []),
    querySelector: () => null, getElementsByTagName: () => [], getElementById: () => null,
    addEventListener: on(L.doc), removeEventListener: off(L.doc),
    dispatchEvent(e) { if (e.type === 'pixelgo:event') out.sent.push(e.detail.name); (L.doc[e.type] || []).forEach((f) => f(e)); return true; },
  };
  class MutationObserver { constructor(f) { this.f = f; } observe(el) { el.watch.push(this); this.el = el; } disconnect() { this.el.watch = this.el.watch.filter((x) => x !== this); } }
  class CustomEvent { constructor(n, o) { this.type = n; this.detail = o && o.detail; } }
  const window = { addEventListener: on(L.win), removeEventListener: off(L.win), MutationObserver, innerWidth: 1000, Gooike: opts.gooike };
  const store = { getItem: () => null, setItem() {} };
  Object.assign(window, { localStorage: store, sessionStorage: store, crypto: require('crypto').webcrypto });
  const navigator = { userAgent: 'x', sendBeacon: (u, b) => { const o = JSON.parse(b); if (o.t === 'e') out.sent.push(o.n); return true; } };
  const location = { href: 'https://shop.test/', pathname: '/', search: opts.search || '', host: 'shop.test', protocol: 'https:' };
  const setTimeout = (f) => { timers.push(f); return f; }, clearTimeout = (id) => { timers = timers.filter((f) => f !== id); };
  class FakeDate extends Date { static now() { return now; } }
  new Function('window', 'document', 'location', 'navigator', 'CustomEvent', 'MutationObserver', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date', src)(
    window, document, location, navigator, CustomEvent, MutationObserver, setTimeout, clearTimeout, () => 0, () => {}, FakeDate);
  const form = (attrs) => ({
    tagName: 'FORM', id: '', attrs, watch: [], valid: true, invalid: null, own: null,
    matches(sel) { return sel.split(',').some((s) => { s = s.trim(); return s[0] === '[' ? s.slice(1, -1) in attrs : s === '.' + attrs.class || s === '#' + attrs.id; }); },
    closest(sel) { return this.matches(sel) ? this : null; }, getAttribute(k) { return k in attrs ? attrs[k] : null; },
    querySelector(sel) { return sel === '[aria-invalid="true"]' ? this.invalid : null; }, checkValidity() { return this.valid; },
    state(s) { attrs['data-wb-state'] = s; this.watch.slice().forEach((w) => w.f()); },
    submit(stop) {
      now += 5000;
      const e = { type: 'submit', target: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
      (L.doc.submit || []).slice().forEach((f) => f(e));
      if (this.own) this.own(e);
      if (!stop) (L.win.submit || []).slice().forEach((f) => f(e));
      timers.splice(0).forEach((f) => f());
    },
  });
  const fire = (t, target) => { now += 5000; (L.doc[t] || []).forEach((f) => f({ type: t, target })); };
  return { out, jar, form, fire };
}

if (mode === 'forms') {
  const res = {}, run = (name, f) => { const p = page({}); f(p); res[name] = p.out.sent.filter((n) => n === 'Lead' || n === 'form' || n === 'Comment').length; };
  run('contact form refused', (p) => { const f = p.form({ class: 'wpcf7-form' }); f.own = (e) => e.preventDefault(); f.submit(); f.submit(); });
  run('contact form sent', (p) => { const f = p.form({ class: 'wpcf7-form' }); f.submit(); p.fire('wpcf7mailsent', f); });
  run('builder form refused, then sent', (p) => { const f = p.form({ 'data-wb-form': '' }); f.submit(); f.state('sending'); f.state('error'); f.submit(); f.submit(); f.state('sending'); f.state('sent'); });
  run('design form sent', (p) => { const f = p.form({ 'data-wb-code-form': 'x' }); f.submit(); f.state('sent'); });
  run('other form with an empty field', (p) => { const f = p.form({ class: 'x' }); f.valid = false; f.submit(); });
  run('other form refused by its script', (p) => { const f = p.form({ class: 'x' }); f.own = (e) => { e.preventDefault(); f.invalid = {}; }; f.submit(); });
  run('other form sent', (p) => { p.form({ class: 'x' }).submit(); });
  run('other form sent by its script', (p) => { const f = p.form({ class: 'x' }); f.own = (e) => e.preventDefault(); f.submit(true); });
  console.log(JSON.stringify(res));
} else {
  const res = {};
  for (const [name, c] of Object.entries(JSON.parse(arg))) {
    const p = page({ ...c, gooike: c.granted === undefined ? undefined : { granted: () => c.granted } });
    if (c.granted !== undefined) p.fire('gooike:ready');
    if (c.then !== undefined) { c.granted = c.then; p.fire('gooike:consent'); }
    res[name] = p.jar.has('goo_order_attribution') ? decodeURIComponent(p.jar.get('goo_order_attribution')) : '';
  }
  console.log(JSON.stringify(res));
}
