/*
 * About Pursae: the big mark in the hero leans toward the pointer in 3D (rotateX/Y with a slight skew)
 * and its eyes follow it; close to the mark the lean is full, elsewhere in the hero it is a hint.
 * Nothing moves when the visitor asks for reduced motion.
 */
(function () {
	'use strict';
	var hero = document.querySelector('.px-about__hero');
	var big = hero && hero.querySelector('.px-about__big');
	if (!big || (window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches)) {
		return;
	}
	var tilt = big.querySelector('.px-about__tilt');
	var pupils = big.querySelector('.px-pupils');
	var clamp = function (v) { return Math.max(-1, Math.min(1, v)); };

	hero.addEventListener('pointermove', function (e) {
		var r = big.getBoundingClientRect();
		if (!r.width) {
			return;
		}
		var dx = (e.clientX - (r.left + r.width / 2)) / r.width;
		var dy = (e.clientY - (r.top + r.height / 2)) / r.height;
		var near = Math.abs(dx) < 1.4 && Math.abs(dy) < 1.4;
		var k = near ? 1 : 0.35;
		var ry = clamp(dx) * 28 * k;
		var rx = -clamp(dy) * 22 * k;
		big.classList.toggle('is-near', near);
		tilt.style.transform = 'rotateY(' + ry + 'deg) rotateX(' + rx + 'deg) skewY(' + (-ry / 6) + 'deg) scale(' + (near ? 1.06 : 1) + ')';
		if (pupils) {
			pupils.style.transform = 'translate(' + clamp(dx) * 2.2 + 'px,' + clamp(dy) * 1.8 + 'px)';
		}
	});
	hero.addEventListener('pointerleave', function () {
		big.classList.remove('is-near');
		tilt.style.transform = '';
		if (pupils) {
			pupils.style.transform = '';
		}
	});
}());
