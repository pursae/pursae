// Runs admin scripts on a page of the store admin and prints what the browser would submit, as JSON.
// usage: node goo_admin_harness.cjs <path to jsdom> <script.js>… < {"html", "url", "form", "steps", "read"}
// A step is {"sel", "value"} (type into the field and leave it), {"sel"} (click) or {"sel", "visible": true}.
// form is a selector of the form (or of something in it); read are selectors whose text is returned.
const fs = require('fs');
const [, , jsdom, ...scripts] = process.argv;
const { JSDOM } = require(jsdom);
const input = JSON.parse(fs.readFileSync(0, 'utf8'));
const dom = new JSDOM(input.html, { url: input.url, runScripts: 'outside-only', pretendToBeVisual: true });
const { window } = dom;
const { document } = window;
const out = { fields: [], pressed: '', confirms: [], text: {}, visible: {} };
window.confirm = (m) => { out.confirms.push(m); return true; };
window.alert = (m) => { throw new Error('alert: ' + m); };
const one = (sel) => {
	const el = document.querySelector(sel);
	if (!el) { throw new Error('no element matches ' + sel); }
	return el;
};
const shown = (el) => {
	for (let e = el; e && e.nodeType === 1; e = e.parentNode) {
		if (e.hidden || window.getComputedStyle(e).display === 'none') { return false; }
	}
	return true;
};
for (const f of scripts) { window.eval(fs.readFileSync(f, 'utf8')); }
document.addEventListener('submit', (e) => {
	out.pressed = e.submitter ? e.submitter.name + '=' + e.submitter.value : '';
	e.preventDefault();
});
for (const s of input.steps || []) {
	const el = one(s.sel);
	if (s.visible) {
		out.visible[s.sel] = shown(el);
	} else if ('value' in s) {
		el.focus();
		el.value = s.value;
		el.dispatchEvent(new window.Event('input', { bubbles: true }));
		el.dispatchEvent(new window.Event('change', { bubbles: true }));
	} else {
		el.click();
	}
}
for (const sel of input.read || []) { out.text[sel] = one(sel).textContent.trim(); }
out.fields = [...new window.FormData(one(input.form).closest('form'))].filter(([, v]) => typeof v === 'string');
process.stdout.write(JSON.stringify(out));
