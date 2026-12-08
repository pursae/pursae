/**
 * Pursae Modern › the account menu at the foot of the sidebar (partials/admin-menu.html, modern/menu.css).
 *
 * The user row opens a small menu above it: profile links, Light / Dark / System for the content area and
 * Log Out. The colour scheme is the one the header's switch sets (localStorage pm-content-scheme,
 * html.pm-content-dark); "system" follows the operating system and changes with it.
 */
(function () {
	'use strict';
	var btn = document.getElementById('pm-menu-user');
	var menu = document.getElementById('pm-user-menu');
	if (!btn || !menu) {
		return;
	}
	var root = document.documentElement;
	var KEY = 'pm-content-scheme';
	var media = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
	var schemes = menu.querySelectorAll('[data-pm-scheme]');

	function saved() {
		try {
			return localStorage.getItem(KEY) || 'light';
		} catch (e) {
			return 'light';
		}
	}
	function apply(mode) {
		var dark = mode === 'dark' || (mode === 'system' && media && media.matches);
		if (root.classList.contains('pm-content-dark') !== dark) {
			root.classList.toggle('pm-content-dark', dark);
		}
		var tog = document.getElementById('pm-scheme-toggle');
		if (tog) {
			tog.setAttribute('aria-pressed', dark ? 'true' : 'false');
		}
		schemes.forEach(function (b) {
			var on = b.getAttribute('data-pm-scheme') === mode;
			b.classList.toggle('is-active', on);
			b.setAttribute('aria-pressed', on ? 'true' : 'false');
		});
	}
	schemes.forEach(function (b) {
		b.addEventListener('click', function () {
			var mode = b.getAttribute('data-pm-scheme');
			try {
				localStorage.setItem(KEY, mode);
			} catch (e) { /* private mode: this page only */ }
			apply(mode);
		});
	});
	if (media) {
		var follow = function () {
			if (saved() === 'system') {
				apply('system');
			}
		};
		if (media.addEventListener) {
			media.addEventListener('change', follow);
		} else if (media.addListener) {
			media.addListener(follow);
		}
	}
	// the header's switch sets light or dark: keep the segmented control in step
	new MutationObserver(function () {
		var mode = saved();
		schemes.forEach(function (b) { b.classList.toggle('is-active', b.getAttribute('data-pm-scheme') === mode); });
	}).observe(root, { attributes: true, attributeFilter: ['class'] });

	function open() {
		menu.hidden = false;
		btn.setAttribute('aria-expanded', 'true');
		btn.classList.add('is-open');
		apply(saved());
	}
	function close(focus) {
		if (menu.hidden) {
			return;
		}
		menu.hidden = true;
		btn.setAttribute('aria-expanded', 'false');
		btn.classList.remove('is-open');
		if (focus) {
			btn.focus();
		}
	}
	btn.addEventListener('click', function (e) {
		e.preventDefault();
		if (menu.hidden) {
			open();
		} else {
			close();
		}
	});
	document.addEventListener('click', function (e) {
		if (!menu.hidden && !menu.contains(e.target) && !btn.contains(e.target)) {
			close();
		}
	});
	document.addEventListener('keydown', function (e) {
		if (e.key === 'Escape' && !menu.hidden) {
			close(true);
		}
	});
	apply(saved());
})();
