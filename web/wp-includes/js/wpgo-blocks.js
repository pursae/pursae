/**
 * Pursae: the Accordion and Tabs blocks and the Image block's "Enlarge on click"
 * (core drives them with the Interactivity API; this is the same behaviour in plain JavaScript,
 * on the markup internal/server/block_view.go writes).
 */
( function () {
	var script = document.currentScript;
	var text = script ? script.dataset : {};

	function panelOf( control ) {
		return document.getElementById( control.getAttribute( 'aria-controls' ) || '' );
	}

	/* Accordion */

	function setItem( toggle, open ) {
		var panel = panelOf( toggle );
		var item = toggle.closest( '.wp-block-accordion-item' );
		if ( ! panel || ! item ) {
			return;
		}
		toggle.setAttribute( 'aria-expanded', open ? 'true' : 'false' );
		item.classList.toggle( 'is-open', open );
		if ( open ) {
			panel.removeAttribute( 'hidden' );
		} else {
			panel.setAttribute( 'hidden', 'until-found' );
		}
	}

	function openItem( toggle, open ) {
		var box = toggle.closest( '.wp-block-accordion' );
		if ( open && box && box.dataset.autoclose ) {
			box.querySelectorAll( '.wp-block-accordion-heading__toggle[aria-expanded="true"]' ).forEach( function ( other ) {
				if ( other !== toggle && other.closest( '.wp-block-accordion' ) === box ) {
					setItem( other, false );
				}
			} );
		}
		setItem( toggle, open );
	}

	/* Tabs */

	function tabsOf( tab ) {
		return Array.prototype.slice.call( tab.closest( '[role="tablist"]' ).querySelectorAll( '[role="tab"][aria-controls]' ) );
	}

	function selectTab( tab, focus ) {
		tabsOf( tab ).forEach( function ( other ) {
			var on = other === tab;
			var panel = panelOf( other );
			other.setAttribute( 'aria-selected', on ? 'true' : 'false' );
			if ( on ) {
				other.removeAttribute( 'tabindex' );
			} else {
				other.setAttribute( 'tabindex', '-1' );
			}
			if ( panel ) {
				panel.hidden = ! on;
			}
		} );
		if ( focus ) {
			tab.focus();
		}
	}

	/* A link to something inside a closed panel, or to the panel itself, opens it. */

	function reveal( el ) {
		for ( var node = el; node && node.closest; node = node.parentElement ) {
			var id = node.getAttribute( 'aria-labelledby' );
			var control = id && document.getElementById( id );
			if ( ! control ) {
				continue;
			}
			if ( node.classList.contains( 'wp-block-tab-panel' ) ) {
				selectTab( control );
			} else if ( node.classList.contains( 'wp-block-accordion-panel' ) ) {
				openItem( control, true );
			}
		}
	}

	function revealHash() {
		var id = window.location.hash.slice( 1 );
		if ( ! id ) {
			return;
		}
		try {
			id = decodeURIComponent( id );
		} catch ( e ) {
			return;
		}
		var el = document.getElementById( id );
		if ( el && el.closest( '.wp-block-tab-panel, .wp-block-accordion-panel' ) ) {
			reveal( el );
			el.scrollIntoView();
		}
	}

	/* Image: Enlarge on click */

	var box = null;
	var images = [];
	var current = 0;
	var opener = null;

	function button( className, label, path, onClick ) {
		var b = document.createElement( 'button' );
		b.type = 'button';
		b.className = className;
		b.setAttribute( 'aria-label', label );
		b.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" aria-hidden="true" focusable="false" fill="currentColor"><path d="' + path + '"></path></svg>';
		b.addEventListener( 'click', function ( e ) {
			e.stopPropagation();
			onClick();
		} );
		return b;
	}

	function largest( img ) {
		var best = img.currentSrc || img.src;
		var width = 0;
		( img.getAttribute( 'srcset' ) || '' ).split( /,\s+/ ).forEach( function ( part ) {
			var m = part.trim().match( /^(\S+)\s+(\d+)w$/ );
			if ( m && +m[ 2 ] > width ) {
				width = +m[ 2 ];
				best = m[ 1 ];
			}
		} );
		return best;
	}

	function show( index ) {
		current = ( index + images.length ) % images.length;
		var img = images[ current ];
		var big = box.querySelector( 'img' );
		big.src = largest( img );
		big.alt = img.alt;
		box.setAttribute( 'aria-label', img.alt ? text.enlarged + ': ' + img.alt : text.enlarged );
	}

	function closeBox() {
		if ( ! box ) {
			return;
		}
		box.remove();
		box = null;
		document.documentElement.classList.remove( 'wpgo-lightbox-open' );
		document.documentElement.style.overflow = '';
		if ( opener ) {
			opener.focus();
		}
	}

	function openBox( container ) {
		var gallery = container.closest( '.wp-block-gallery' );
		var own = container.querySelector( 'img' );
		if ( ! own ) {
			return;
		}
		images = gallery ? Array.prototype.slice.call( gallery.querySelectorAll( '.wp-lightbox-container img' ) ) : [ own ];
		opener = container.querySelector( '.lightbox-trigger' );
		box = document.createElement( 'div' );
		box.className = 'wpgo-lightbox';
		box.setAttribute( 'role', 'dialog' );
		box.setAttribute( 'aria-modal', 'true' );
		box.tabIndex = -1;
		box.style.cssText = 'position:fixed;inset:0;z-index:100000;display:flex;align-items:center;justify-content:center;padding:max(3.5rem,4vh) max(1rem,4vw);box-sizing:border-box;background:rgba(0,0,0,.88);color:#fff;cursor:zoom-out';
		var big = document.createElement( 'img' );
		big.style.cssText = 'max-width:100%;max-height:100%;width:auto;height:auto;object-fit:contain';
		var place = 'position:absolute;display:flex;align-items:center;justify-content:center;width:44px;height:44px;padding:0;border:0;border-radius:4px;background:rgba(0,0,0,.4);color:#fff;cursor:pointer;';
		var close = button( 'wpgo-lightbox-close', text.close, 'm13.06 12 6.47-6.47-1.06-1.06L12 10.94 5.53 4.47 4.47 5.53 10.94 12l-6.47 6.47 1.06 1.06L12 13.06l6.47 6.47 1.06-1.06L13.06 12Z', closeBox );
		close.style.cssText = place + 'top:8px;inset-inline-end:8px';
		box.appendChild( big );
		if ( images.length > 1 ) {
			var rtl = getComputedStyle( container ).direction === 'rtl';
			var left = 'M14.6 7l-1.2-1L8 12l5.4 6 1.2-1-4.6-5z';
			var right = 'M10.6 6L9.4 7l4.6 5-4.6 5 1.2 1 5.4-6z';
			var prev = button( 'wpgo-lightbox-prev', text.previous, rtl ? right : left, function () { show( current - 1 ); } );
			var next = button( 'wpgo-lightbox-next', text.next, rtl ? left : right, function () { show( current + 1 ); } );
			prev.style.cssText = place + 'top:calc(50% - 22px);inset-inline-start:8px';
			next.style.cssText = place + 'top:calc(50% - 22px);inset-inline-end:8px';
			box.appendChild( prev );
			box.appendChild( next );
		}
		box.appendChild( close );
		box.addEventListener( 'click', closeBox );
		box.addEventListener( 'keydown', function ( e ) {
			var rtlKeys = getComputedStyle( box ).direction === 'rtl';
			if ( e.key === 'Escape' ) {
				e.stopPropagation();
				closeBox();
			} else if ( images.length > 1 && ( e.key === 'ArrowRight' || e.key === 'ArrowLeft' ) ) {
				show( current + ( ( e.key === 'ArrowRight' ) === ! rtlKeys ? 1 : -1 ) );
			} else if ( e.key === 'Tab' ) { // the dialog keeps the focus
				var stops = box.querySelectorAll( 'button' );
				var first = stops[ 0 ];
				var last = stops[ stops.length - 1 ];
				if ( e.shiftKey && ( document.activeElement === first || document.activeElement === box ) ) {
					e.preventDefault();
					last.focus();
				} else if ( ! e.shiftKey && document.activeElement === last ) {
					e.preventDefault();
					first.focus();
				}
			}
		} );
		document.body.appendChild( box );
		document.documentElement.classList.add( 'wpgo-lightbox-open' );
		document.documentElement.style.overflow = 'hidden';
		show( Math.max( 0, images.indexOf( own ) ) );
		close.focus();
	}

	document.addEventListener( 'click', function ( e ) {
		var t = e.target.closest ? e.target : e.target.parentNode;
		if ( ! t || ! t.closest ) {
			return;
		}
		var toggle = t.closest( '.wp-block-accordion-heading__toggle[aria-controls]' );
		if ( toggle ) {
			openItem( toggle, toggle.getAttribute( 'aria-expanded' ) !== 'true' );
			return;
		}
		var tab = t.closest( '.wp-block-tab-list [role="tab"][aria-controls]' );
		if ( tab ) {
			selectTab( tab );
			return;
		}
		var container = t.closest( '.wp-lightbox-container' );
		if ( container && ( t.closest( '.lightbox-trigger' ) || t.tagName === 'IMG' ) ) {
			e.preventDefault();
			openBox( container );
		}
	} );

	document.addEventListener( 'keydown', function ( e ) {
		var tab = e.target.closest && e.target.closest( '.wp-block-tab-list [role="tab"][aria-controls]' );
		if ( ! tab ) {
			return;
		}
		var tabs = tabsOf( tab );
		var i = tabs.indexOf( tab );
		var rtl = getComputedStyle( tab ).direction === 'rtl';
		var to = { ArrowRight: i + ( rtl ? -1 : 1 ), ArrowLeft: i + ( rtl ? 1 : -1 ), Home: 0, End: tabs.length - 1 }[ e.key ];
		if ( to === undefined ) {
			return;
		}
		e.preventDefault();
		selectTab( tabs[ ( to + tabs.length ) % tabs.length ], true );
	} );

	/* The browser's "find in page" and links to a text open a closed accordion panel by themselves. */
	document.addEventListener( 'beforematch', function ( e ) {
		if ( e.target.closest ) {
			reveal( e.target );
		}
	}, true );

	window.addEventListener( 'hashchange', revealHash );
	revealHash();
}() );
