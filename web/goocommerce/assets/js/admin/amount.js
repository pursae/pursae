/* Amounts in the store's number format, for the store admin's scripts: the browser's twin of
   gooPlainAmountSep(), gooAmountInput() and gooNumberFormat() (goo_money.go). parse(text) is the number a
   typed amount means, or null when it is not one; input(n) writes it for a field; format(n) for reading. */
(function (root) {
	'use strict';
	root.gooAmount = function (dec, thousand, decimals) {
		dec = dec || '.';
		thousand = thousand || '';
		decimals = decimals >= 0 ? decimals : 2;
		function parse(text) {
			var v = String(text === null || text === undefined ? '' : text).trim().replace(/[ \u00a0\u202f']/g, '');
			if (thousand && thousand !== '.' && thousand !== ',') { v = v.split(thousand).join(''); }
			if (dec !== '.' && dec !== ',') {
				v = v.split(dec).join('.');
			} else {
				var other = dec === ',' ? '.' : ',';
				var m = /^([-+]?)([^-+]*)$/.exec(v);
				if (!m) { return null; }
				var parts = m[2].split(dec);
				if (parts.length > 2) { return null; }
				var hasDec = parts.length === 2, whole = parts[0], frac = hasDec ? parts[1] : '';
				if (whole.indexOf(other) >= 0) {
					var groups = whole.split(other);
					var grouping = /^[^0].{0,2}$/.test(groups[0]) && groups.slice(1).every(function (g) { return g.length === 3; });
					if (grouping) {
						whole = groups.join('');
					} else if (!hasDec && groups.length === 2) { // "12.50" in a store with a decimal comma
						whole = groups[0];
						frac = groups[1];
						hasDec = true;
					} else {
						return null;
					}
				}
				if (frac.indexOf(other) >= 0) { return null; }
				v = (m[1] === '-' ? '-' : '') + whole + (hasDec ? '.' + frac : '');
			}
			return /^[-+]?(\d+\.?\d*|\.\d+)$/.test(v) ? parseFloat(v) : null;
		}
		// Half away from zero, on the 15 digits the amount is written with, like gooRound().
		function round(n) {
			var p = Math.pow(10, decimals);
			return (n < 0 ? -1 : 1) * Math.round(parseFloat((Math.abs(n) * p).toPrecision(15))) / p;
		}
		function input(n) { return round(n).toFixed(decimals).replace('.', dec); }
		function format(n) {
			var s = round(Math.abs(n)).toFixed(decimals).split('.');
			s[0] = s[0].replace(/\B(?=(\d{3})+$)/g, function () { return thousand; });
			return (round(n) < 0 ? '-' : '') + s.join(dec);
		}
		return { parse: parse, round: round, input: input, format: format };
	};
})(this);
