/**
 * Pursae Modern › page enhancer (loaded on every admin screen of the Modern theme, partials/layout.html).
 *
 * WordPress and Pursae plugin screens keep their markup; this script only regroups it into the reference
 * panel's shapes:
 *  - list views (All | Published) lose the brackets around their counts (modern/lists.css draws them as tabs);
 *  - a settings form (headings + table.form-table, on Settings, Profile and any plugin page) becomes trays:
 *    a title block, one tray per table, short rows two to a line, several trays in two columns, Save at
 *    the end (modern/settings.css, body.pm-settings).
 * Copy shown by the script comes from hidden markup rendered (and translated) by the server: #pm-set-copy.
 */
(function () {
	'use strict';
	var body = document.body;

	// List views: "All (3)" → "All 3".
	document.querySelectorAll('#wpbody ul.subsubsub .count').forEach(function (c) {
		c.textContent = c.textContent.replace(/^\s*\(\s*|\s*\)\s*$/g, '');
	});

	var wrap = document.querySelector('#wpbody-content > .wrap');
	if (!wrap || wrap.classList.contains('pm-home')) return; // Modern-only templates draw themselves
	// Screens whose forms are editors rather than settings stay as they are.
	var skip = ['post-php', 'post-new-php', 'site-editor-php', 'nav-menus-php', 'widgets-php', 'customize-php', 'media-new-php', 'upload-php'];
	for (var i = 0; i < skip.length; i++) if (body.classList.contains(skip[i])) return;

	var copy = document.getElementById('pm-set-copy'), screen = null;
	if (copy) body.classList.forEach(function (c) { if (!screen && copy.querySelector('[data-for="' + c + '"]')) screen = c; });

	// The settings tables of the page: not inside boxes, list tables or dialogs (those keep their own frames).
	var tables = [].slice.call(wrap.querySelectorAll('table.form-table')).filter(function (t) {
		return !t.closest('.postbox, .inside, .wp-list-table, .media-modal, .pm-tray, .card, .stuffbox, [role=dialog]');
	});
	if (!screen && !tables.length) return;

	body.classList.add('pm-settings');
	wrap.classList.add('pm-home');

	// Title block: the h1 with the page's line of copy and its title actions.
	var h1 = wrap.querySelector('h1');
	if (h1 && h1.classList.contains('screen-reader-text')) h1 = null;
	if (h1 && !h1.closest('.pm-set-head')) {
		var head = document.createElement('header');
		head.className = 'pm-set-head';
		h1.parentNode.insertBefore(head, h1);
		head.appendChild(h1);
		var line = screen && copy.querySelector('[data-for="' + screen + '"]');
		if (line) {
			var sub = document.createElement('p');
			sub.textContent = line.textContent;
			head.appendChild(sub);
		}
		[].slice.call(wrap.querySelectorAll(':scope > .page-title-action')).forEach(function (a) { head.appendChild(a); });
		// WordPress's common.js puts notices after .wp-header-end (else after the first h1, which is now
		// inside the title block): give it the marker after the block.
		if (!wrap.querySelector('.wp-header-end')) {
			var end = document.createElement('hr');
			end.className = 'wp-header-end';
			head.parentNode.insertBefore(end, head.nextSibling);
		}
	}
	// A tray without its own heading is named after the screen ("Cache Settings" → "Cache").
	var plain = (document.title.split(' \u2039')[0] || (h1 ? h1.textContent : '')).trim();
	plain = plain.replace(/\s+Settings$/, '') || plain;
	// Plugin screens (no line of copy of their own) keep the page's full width.
	if (!screen) wrap.classList.add('pm-settings--wide');

	tables.forEach(function (t) {
		var desc = [], prev = t.previousElementSibling;
		// The table's intro: paragraphs, or a description block (Commerce: div#<section>-description).
		while (prev && ((prev.tagName === 'P' && !prev.classList.contains('submit')) ||
			(prev.tagName === 'DIV' && (/-description$/.test(prev.id) || prev.classList.contains('description'))))) {
			desc.unshift(prev);
			prev = prev.previousElementSibling;
		}
		var h = prev && /^H[234]$/.test(prev.tagName) ? prev : null;
		var sec = document.createElement('section');
		sec.className = 'pm-tray pm-set';
		var hd = document.createElement('header');
		hd.className = 'pm-tray__head';
		var panel = document.createElement('div');
		panel.className = 'pm-tray__panel';
		t.parentNode.insertBefore(sec, h || desc[0] || t);
		if (!h) { h = document.createElement('h2'); h.textContent = plain; }
		if (!h.textContent.trim()) hd.hidden = true;
		hd.appendChild(h);
		sec.appendChild(hd);
		sec.appendChild(panel);
		if (desc.length === 1 && desc[0].textContent.length < 90 && !desc[0].querySelector('a, input, code, select, button')) {
			var m = document.createElement('span');
			m.className = 'pm-tray__meta';
			m.innerHTML = desc[0].innerHTML;
			desc[0].remove();
			hd.appendChild(m);
			desc = [];
		}
		desc.forEach(function (d) { d.classList.add('pm-set__intro'); panel.appendChild(d); });
		panel.appendChild(t);
		plain = '';

		// Two-up: short rows side by side; text areas, option lists, nested tables and long help take the full width.
		var rows = [].slice.call(t.querySelectorAll(':scope > tbody > tr, :scope > tr')).filter(function (r) {
			return getComputedStyle(r).display !== 'none';
		}), halves = [];
		rows.forEach(function (r) {
			var td = r.querySelector('td'), txt = 0;
			if (td) td.querySelectorAll('.description').forEach(function (p) { txt += p.textContent.trim().length; });
			var wide = !td || !r.querySelector('th') ||
				td.querySelector('textarea, table, ul, ol, select[multiple], .wp-pwd, img, iframe, .CodeMirror, .wp-editor-wrap') ||
				td.querySelectorAll('input[type=checkbox], input[type=radio]').length > 3 || txt > 140;
			if (wide) r.classList.add('pm-wide'); else halves.push(r);
		});
		if (halves.length % 2) halves[halves.length - 1].classList.add('pm-wide'); // the grid packs the rest densely
	});

	// Several trays side by side in one form become two columns of trays (each to the shorter column), but
	// only when nothing visible sits between them; Save then closes the page. One tray: Save in its foot.
	var forms = [].slice.call(wrap.querySelectorAll('form'));
	if (!forms.length) forms = [wrap];
	forms.forEach(function (f) {
		var subm = f.querySelector('p.submit:not(.pm-set p.submit)'), trays = [].slice.call(f.querySelectorAll('.pm-set'));
		if (!trays.length) return;
		var siblings = trays.length > 1 && trays.every(function (t) { return t.parentNode === trays[0].parentNode; });
		if (siblings) {
			for (var n = trays[0].nextElementSibling; n && n !== trays[trays.length - 1]; n = n.nextElementSibling) {
				if (!n.classList.contains('pm-set') && n.offsetHeight > 0) { siblings = false; break; }
			}
		}
		if (siblings) {
			var cols = document.createElement('div');
			cols.className = 'pm-set-cols';
			var a = document.createElement('div'), b = document.createElement('div');
			a.className = b.className = 'pm-set-col';
			cols.appendChild(a);
			cols.appendChild(b);
			trays[0].parentNode.insertBefore(cols, trays[0]);
			wrap.classList.add('pm-settings--cols');
			trays.forEach(function (t, i) { t.style.order = i; (a.offsetHeight <= b.offsetHeight ? a : b).appendChild(t); });
			if (subm && subm.parentNode === cols.parentNode && cols.compareDocumentPosition(subm) & Node.DOCUMENT_POSITION_FOLLOWING) {
				var ft = document.createElement('div');
				ft.className = 'pm-set__foot pm-set__foot--page';
				ft.appendChild(subm);
				cols.parentNode.insertBefore(ft, cols.nextSibling);
			}
			return;
		}
		var last = trays[trays.length - 1];
		if (!subm || !(last.compareDocumentPosition(subm) & Node.DOCUMENT_POSITION_FOLLOWING)) return;
		var foot = document.createElement('div');
		foot.className = 'pm-set__foot';
		foot.appendChild(subm);
		last.querySelector('.pm-tray__panel').appendChild(foot);
	});

	// Application Passwords (profile, user-edit): its own full-width tray after the profile fields.
	var app = document.getElementById('application-passwords-section');
	if (app && !app.classList.contains('pm-tray')) {
		var ah = app.querySelector(':scope > h2'), apanel = document.createElement('div');
		apanel.className = 'pm-tray__panel';
		while (ah && ah.nextSibling) apanel.appendChild(ah.nextSibling);
		var ahd = document.createElement('header');
		ahd.className = 'pm-tray__head';
		if (ah) ahd.appendChild(ah);
		app.appendChild(ahd);
		app.appendChild(apanel);
		app.classList.add('pm-tray', 'pm-set', 'pm-set--full');
	}
})();

/* Add Themes (pages/theme-install-modern.html): when the categories are one scrolling row of chips
   (narrow screens), bring the current one into view. */
(function () {
	'use strict';
	var a = document.querySelector('.pm-themes__cats a.is-current');
	var row = a && a.closest('.pm-themes__cats');
	if (!row || row.scrollWidth <= row.clientWidth) return;
	var r = row.getBoundingClientRect(), c = a.getBoundingClientRect();
	row.scrollLeft += c.left - r.left - (r.width - c.width) / 2;
})();
