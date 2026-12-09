/**
 * Admin (both themes) › notification tray in the admin bar (layout.html loads it for both admin themes).
 *
 * Standing notices (plugin, licence, mail, security and update ones, marked data-pm-tray by the server:
 * notice.Tray in admin.go) move from the page into a bell in the top bar. The bell's badge shows how many
 * there are, coloured by the most serious one: red for errors, yellow for warnings, blue otherwise.
 * Notices about what the user just did ("Settings saved") are not marked and stay in the page.
 *
 * Each notice element is moved, not copied, so its own links and scripts (Switch back, Dismiss, the
 * Pursae updates notice's fetch) keep working. A dismissible notice without a server action of its own
 * can be hidden in this browser; it comes back if its text changes. Without JavaScript, or on phones
 * (where WordPress's own toolbar is kept), every notice stays in the page.
 */
(function () {
	'use strict';
	var item = document.getElementById('wp-admin-bar-pm-notify');
	var btn = document.getElementById('pm-notify-toggle');
	var panel = document.getElementById('pm-notify');
	if (!item || !btn || !panel || !window.matchMedia || !window.matchMedia('(min-width: 783px)').matches) {
		return;
	}
	var list = panel.querySelector('.pm-notify__list');
	var badge = btn.querySelector('.pm-notify-badge');
	var count = panel.querySelector('.pm-notify__count');
	var KEY = 'pm-notify-hidden';
	var RANK = { error: 3, warning: 2, info: 1, success: 1 };

	function hiddenSet() {
		try {
			return JSON.parse(localStorage.getItem(KEY) || '[]');
		} catch (e) {
			return [];
		}
	}
	function hash(s) {
		var h = 5381;
		for (var i = 0; i < s.length; i++) {
			h = ((h << 5) + h + s.charCodeAt(i)) | 0;
		}
		return (h >>> 0).toString(36);
	}
	function level(n) {
		var m = /notice-(error|warning|info|success)/.exec(n.className);
		return m ? m[1] : 'info';
	}

	var hidden = hiddenSet();
	var items = [];
	document.querySelectorAll('#wpbody [data-pm-tray]').forEach(function (n) {
		var lv = level(n);
		var key = hash(n.textContent.replace(/\s+/g, ' ').trim());
		if (hidden.indexOf(key) !== -1) {
			n.remove();
			return;
		}
		var dismissible = n.classList.contains('is-dismissible') && !n.querySelector('a[id$="-dismiss"], [data-pm-dismiss]');
		// common.js would add its own close button to .is-dismissible, and on ready it moves every notice that
		// is not .inline back under the page title
		n.classList.remove('is-dismissible');
		n.classList.add('inline', 'pm-notify__notice');
		var li = document.createElement('li');
		li.className = 'pm-notify__item is-' + lv;
		li.dataset.key = key;
		var dot = document.createElement('span');
		dot.className = 'pm-notify__dot';
		dot.setAttribute('aria-hidden', 'true');
		li.appendChild(dot);
		li.appendChild(n);
		if (dismissible) {
			var x = document.createElement('button');
			x.type = 'button';
			x.className = 'pm-notify__hide';
			x.setAttribute('aria-label', 'Hide this notification');
			x.innerHTML = '<svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="m4 4 8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';
			x.addEventListener('click', function () {
				var h = hiddenSet();
				h.push(key);
				try {
					localStorage.setItem(KEY, JSON.stringify(h.slice(-50)));
				} catch (e) { /* private mode: hidden for this page only */ }
				remove(li);
			});
			li.appendChild(x);
		}
		// the Pursae updates notice removes itself after its fetch: drop its row with it
		new MutationObserver(function () {
			if (!li.contains(n)) {
				remove(li);
			}
		}).observe(li, { childList: true });
		list.appendChild(li);
		items.push({ li: li, rank: RANK[lv] || 1 });
	});

	function remove(li) {
		items = items.filter(function (it) { return it.li !== li; });
		li.remove();
		refresh();
	}
	function refresh() {
		var top = 0;
		items.forEach(function (it) { top = Math.max(top, it.rank); });
		var cls = top >= 3 ? 'is-error' : top === 2 ? 'is-warning' : 'is-info';
		btn.classList.remove('is-error', 'is-warning', 'is-info', 'has-items');
		if (items.length) {
			btn.classList.add('has-items', cls);
		}
		badge.textContent = items.length > 9 ? '9+' : items.length ? String(items.length) : '';
		count.textContent = items.length ? String(items.length) : '';
		panel.classList.toggle('is-empty', !items.length);
		btn.setAttribute('aria-label', items.length ? 'Notifications (' + items.length + ')' : 'Notifications');
	}

	function open() {
		panel.hidden = false;
		btn.setAttribute('aria-expanded', 'true');
		item.classList.add('is-open');
	}
	function close() {
		panel.hidden = true;
		btn.setAttribute('aria-expanded', 'false');
		item.classList.remove('is-open');
	}
	btn.addEventListener('click', function (e) {
		e.preventDefault();
		e.stopPropagation();
		if (panel.hidden) {
			open();
		} else {
			close();
		}
	});
	document.addEventListener('click', function (e) {
		if (!panel.hidden && !item.contains(e.target)) {
			close();
		}
	});
	document.addEventListener('keydown', function (e) {
		if (e.key === 'Escape' && !panel.hidden) {
			close();
			btn.focus();
		}
	});

	item.hidden = false;
	refresh();
})();
