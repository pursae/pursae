/**
 * Pursae Modern › Screen Options and Help as a modal (layout.html loads it for Modern only).
 *
 * WordPress (common.js screenMeta) slides #screen-meta down above the page. Here the two toggles in
 * #screen-meta-links open the matching panel (#screen-options-wrap or #contextual-help-wrap) in a centred
 * dialog over a backdrop instead; Escape, the close button or a click on the backdrop closes it. The panels
 * keep their own markup, so the column checkboxes and "per page" form work as before.
 */
(function () {
	'use strict';
	var meta = document.getElementById('screen-meta');
	var links = document.getElementById('screen-meta-links');
	if (!meta || !links) {
		return;
	}
	// room for the toggles beside the page head (components.css, --pm-meta-w)
	function room() {
		var w = links.offsetWidth;
		document.body.style.setProperty('--pm-meta-w', w ? (w + 12) + 'px' : '0px');
	}
	room();
	window.addEventListener('resize', room);

	var backdrop = document.createElement('div');
	backdrop.className = 'pm-meta-backdrop';
	backdrop.hidden = true;
	document.body.appendChild(backdrop);

	var close = document.createElement('button');
	close.type = 'button';
	close.className = 'pm-meta-close';
	close.setAttribute('aria-label', 'Close');
	close.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg>';
	meta.insertBefore(close, meta.firstChild);
	meta.setAttribute('role', 'dialog');
	meta.setAttribute('aria-modal', 'true');

	var opener = null;
	var toggles = links.querySelectorAll('.show-settings');

	function shut() {
		if (!document.body.classList.contains('pm-meta-open')) {
			return;
		}
		document.body.classList.remove('pm-meta-open');
		backdrop.hidden = true;
		meta.style.display = '';
		toggles.forEach(function (t) { t.setAttribute('aria-expanded', 'false'); });
		if (opener) {
			opener.focus();
		}
	}

	function open(btn) {
		var id = btn.getAttribute('aria-controls');
		var panel = id && document.getElementById(id);
		if (!panel) {
			return;
		}
		meta.querySelectorAll('#screen-options-wrap, #contextual-help-wrap').forEach(function (p) {
			p.classList.toggle('hidden', p !== panel);
			p.style.display = '';
		});
		meta.setAttribute('aria-label', btn.textContent.trim());
		toggles.forEach(function (t) { t.setAttribute('aria-expanded', t === btn ? 'true' : 'false'); });
		opener = btn;
		meta.style.display = 'block';
		backdrop.hidden = false;
		document.body.classList.add('pm-meta-open');
		panel.focus();
	}

	// Capture phase: runs before WordPress's own click handler on the toggles, which it then never sees.
	document.addEventListener('click', function (e) {
		var btn = e.target.closest && e.target.closest('#screen-meta-links .show-settings');
		if (!btn) {
			return;
		}
		e.preventDefault();
		e.stopImmediatePropagation();
		if (document.body.classList.contains('pm-meta-open') && opener === btn) {
			shut();
		} else {
			open(btn);
		}
	}, true);
	close.addEventListener('click', shut);
	backdrop.addEventListener('click', shut);
	document.addEventListener('keydown', function (e) {
		if (e.key === 'Escape') {
			shut();
		}
	});
})();
