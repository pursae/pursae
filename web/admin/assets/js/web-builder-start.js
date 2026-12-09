/*
 * Web Builder › Get Started (web-builder-start.html, webbuilder_start.go).
 *
 *   [data-wbs-copy="<id>"]   copies the text of #<id> (a textarea's value) and shows the matching
 *                            [data-wbs-copied="<id>"] for a moment.
 *   #wbs-watch               polls data-status-url while the page is visible; when the site's builder
 *                            content differs from data-baseline the AI has built something, so the
 *                            "Open in the editor" message shows (.is-ready).
 *   .wbs-frame               the design gallery frame, kept as tall as its document.
 *
 * The texts live in the template, so the admin page translator translates them.
 */
(function () {
	'use strict';

	function copyText(text) {
		if (navigator.clipboard && window.isSecureContext) {
			return navigator.clipboard.writeText(text);
		}
		return new Promise(function (resolve, reject) {
			var ta = document.createElement('textarea');
			ta.value = text;
			ta.setAttribute('readonly', '');
			ta.className = 'screen-reader-text';
			document.body.appendChild(ta);
			ta.select();
			var ok = false;
			try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
			document.body.removeChild(ta);
			if (ok) { resolve(); } else { reject(new Error('copy failed')); }
		});
	}

	document.addEventListener('click', function (e) {
		var btn = e.target && e.target.closest ? e.target.closest('[data-wbs-copy]') : null;
		if (!btn) {
			return;
		}
		var id = btn.getAttribute('data-wbs-copy');
		var src = document.getElementById(id);
		if (!src) {
			return;
		}
		var text = 'value' in src && src.tagName === 'TEXTAREA' ? src.value : src.textContent;
		var done = document.querySelector('[data-wbs-copied="' + id + '"]');
		copyText(text.trim() + (src.tagName === 'TEXTAREA' ? ' ' : '')).then(function () {
			if (done) {
				done.classList.add('is-on');
				setTimeout(function () { done.classList.remove('is-on'); }, 2500);
			}
		}, function () {
			if (src.tagName === 'TEXTAREA') {
				src.focus();
				src.select();
			}
		});
	});

	// The design gallery (step "self"): a same-origin frame sized to its document, so the admin page
	// scrolls and every design shows, instead of a box with a scrollbar of its own.
	var frame = document.querySelector('.wbs-frame');
	if (frame) {
		var fit = function () {
			var doc = frame.contentDocument;
			if (!doc || !doc.documentElement) {
				return;
			}
			// The gallery's own height (#root), not the document's, which is never shorter than the frame.
			var root = doc.getElementById('root') || doc.body;
			var h = root ? Math.ceil(root.getBoundingClientRect().height) : 0;
			if (h > 0) {
				frame.style.height = h + 'px';
			}
		};
		frame.addEventListener('load', function () {
			fit();
			var doc = frame.contentDocument;
			if (doc && window.ResizeObserver) {
				new ResizeObserver(fit).observe(doc.getElementById('root') || doc.body);
			} else {
				setInterval(fit, 500);
			}
		});
	}

	var watch = document.getElementById('wbs-watch');
	if (!watch || !window.fetch) {
		return;
	}
	var url = watch.getAttribute('data-status-url');
	var baseline = watch.getAttribute('data-baseline');
	var started = Date.now();
	var LIMIT = 2 * 60 * 60 * 1000; // stop asking after two hours
	var timer = 0;

	function schedule() {
		clearTimeout(timer);
		if (Date.now() - started < LIMIT) {
			timer = setTimeout(check, 4000);
		}
	}

	function check() {
		if (document.hidden) {
			schedule();
			return;
		}
		fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } })
			.then(function (r) { return r.ok ? r.json() : null; })
			.then(function (d) {
				if (d && d.signature && d.signature !== baseline) {
					watch.classList.add('is-ready');
					return;
				}
				schedule();
			}, schedule);
	}

	schedule();
	document.addEventListener('visibilitychange', function () {
		if (!document.hidden && !watch.classList.contains('is-ready')) {
			check();
		}
	});
}());
