/**
 * Admin (both themes) › the block editor's writing canvas in dark mode (layout.html loads it for both admin themes;
 * modern/editor-dark.css darkens the rest of the editor).
 *
 * The canvas is an iframe (iframe[name="editor-canvas"]) the block editor creates, and re-creates when the
 * preview device changes, so it does not see the admin's stylesheets. This adds one <style> to each canvas
 * and keeps its html.pm-canvas-dark class in step with the admin's html.pm-content-dark, so the light/dark
 * switch in the header changes the canvas at once. Text that is black becomes white, the page dark grey;
 * colours the author chose on a block (.has-text-color, .has-background) stay.
 */
(function () {
	'use strict';
	if (!document.body.classList.contains('block-editor-page')) {
		return;
	}
	var root = document.documentElement;
	var CSS = [
		'html.pm-canvas-dark{color-scheme:dark;background:#181818!important}',
		'html.pm-canvas-dark .editor-styles-wrapper :is(.is-root-container,.wp-block-post-content):not(.has-background){background:transparent!important;color:inherit!important}',
		'html.pm-canvas-dark body,html.pm-canvas-dark .editor-styles-wrapper{',
		'--wp--preset--color--base:#181818;--wp--preset--color--contrast:#ededed;',
		'--wp--preset--color--background:#181818;--wp--preset--color--foreground:#ededed;',
		'background:#181818!important;color:#e6e6e6!important}',
		'html.pm-canvas-dark .editor-styles-wrapper :is(h1,h2,h3,h4,h5,h6,.editor-post-title,.wp-block-post-title):not(.has-text-color){color:#f2f2f2!important}',
		'html.pm-canvas-dark .editor-styles-wrapper :is(p,li,blockquote,figcaption,cite,td,th,dt,dd,label,span):not(.has-text-color):not([class*="-color"]){color:inherit}',
		'html.pm-canvas-dark .editor-styles-wrapper a:not(.has-text-color):not(.wp-element-button){color:#7d9bff}',
		'html.pm-canvas-dark .editor-styles-wrapper [data-rich-text-placeholder]::after{color:rgb(255 255 255/.42)!important;opacity:1}',
		'html.pm-canvas-dark .editor-styles-wrapper :is(hr,.wp-block-separator):not(.has-text-color):not(.has-background){border-color:#3a3a3a;color:#3a3a3a}',
		'html.pm-canvas-dark .editor-styles-wrapper :is(pre,code,.wp-block-code):not(.has-background){background:#121212;color:#e6e6e6;border-color:#2b2b2b}',
		'html.pm-canvas-dark .editor-styles-wrapper .wp-block-table :is(td,th){border-color:#3a3a3a}',
		'html.pm-canvas-dark .editor-styles-wrapper .wp-block-quote:not(.has-text-color){border-color:#ededed}',
		'html.pm-canvas-dark .block-editor-button-block-appender{background:#ededed!important;color:#181818!important;box-shadow:none}',
		'html.pm-canvas-dark .block-list-appender__toggle,html.pm-canvas-dark .block-editor-inserter__toggle.components-button.has-icon{background:#ededed;color:#181818}',
		'html.pm-canvas-dark .block-editor-default-block-appender__content{color:rgb(255 255 255/.42)}',
		'html.pm-canvas-dark .components-placeholder:not(.has-illustration){background:#1f1f1f;color:#ededed;box-shadow:inset 0 0 0 1px #3a3a3a}',
		'html.pm-canvas-dark .components-placeholder .components-placeholder__label,html.pm-canvas-dark .components-placeholder .components-placeholder__instructions{color:inherit}'
	].join('');

	function dark() {
		return root.classList.contains('pm-content-dark');
	}
	function paint(frame) {
		var doc;
		try {
			doc = frame.contentDocument;
		} catch (e) {
			return;
		}
		if (!doc || !doc.head) {
			return;
		}
		if (!doc.getElementById('pm-canvas-dark')) {
			var st = doc.createElement('style');
			st.id = 'pm-canvas-dark';
			st.textContent = CSS;
			doc.head.appendChild(st);
		}
		doc.documentElement.classList.toggle('pm-canvas-dark', dark());
	}
	function frames() {
		return document.querySelectorAll('iframe[name="editor-canvas"]');
	}
	function watch(frame) {
		if (frame.dataset.pmDark) {
			return;
		}
		frame.dataset.pmDark = '1';
		frame.addEventListener('load', function () { paint(frame); });
		paint(frame);
		// the block editor writes the canvas after the iframe exists: paint again once it has content
		var tries = 0;
		var t = setInterval(function () {
			paint(frame);
			if (++tries > 20) {
				clearInterval(t);
			}
		}, 250);
	}

	new MutationObserver(function () {
		frames().forEach(watch);
	}).observe(document.body, { childList: true, subtree: true });
	new MutationObserver(function () {
		frames().forEach(paint);
	}).observe(root, { attributes: true, attributeFilter: ['class'] });
	frames().forEach(watch);
})();
