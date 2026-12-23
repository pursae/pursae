package server

import (
	"context"
	"encoding/json"

	"github.com/gin-gonic/gin"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
)

// The Language switcher blocks: polylang/language-switcher for posts, pages, templates and block widgets, and
// polylang/navigation-language-switcher (Polylang Pro's name) inside the Navigation block, where every
// language is a menu item, or one item with a submenu.

const (
	pllSwitcherBlock    = "polylang/language-switcher"
	pllNavSwitcherBlock = "polylang/navigation-language-switcher"
)

// pllSwitcherStyle puts the languages on one line without bullets; it is printed with the first list of a page.
const pllSwitcherStyle = `<style>ul.wp-block-polylang-language-switcher{display:flex;flex-wrap:wrap;gap:.25em 1em;padding:0;list-style:none}ul.wp-block-polylang-language-switcher>li{margin:0;white-space:nowrap}</style>`

func init() {
	render := func(ctx context.Context, b *blocks.Block, _ string) string {
		rc := renderFrom(ctx)
		if rc == nil || rc.s == nil || rc.c == nil || !rc.s.golylangOn() || len(rc.s.pllLanguages(ctx)) == 0 {
			return ""
		}
		a := pllBlockArgs(b)
		out := rc.s.pllSwitcherHTML(rc.c, rc.q, a, "lang_choice_"+rc.uniqueID(""))
		if a.Dropdown {
			return `<div class="wp-block-polylang-language-switcher">` + out + `</div>`
		}
		style := ""
		if !rc.feed && !rc.switcherStyled {
			style, rc.switcherStyled = pllSwitcherStyle, true
		}
		return style + `<ul class="wp-block-polylang-language-switcher">` + out + `</ul>`
	}
	blocks.RegisterDynamic(pllSwitcherBlock, render)
	blocks.RegisterDynamic(pllNavSwitcherBlock, render) // outside a Navigation block
}

// pllBlockArgs are the switcher options in a block's attributes.
func pllBlockArgs(b *blocks.Block) pllSwitcherArgs {
	a := pllDefaultArgs()
	a.Dropdown, a.ShowNames, a.ShowFlags = attrBool(b, "dropdown", false), attrBool(b, "show_names", true), attrBool(b, "show_flags", false)
	a.ForceHome, a.HideCurrent, a.HideIfNoTranslation = attrBool(b, "force_home", false), attrBool(b, "hide_current", false), attrBool(b, "hide_if_no_translation", false)
	return a
}

// pllNavSwitcherItems are the languages as items of a Navigation block; as a dropdown, the current language
// with the others below it.
func (s *Server) pllNavSwitcherItems(rc *renderCtx, b *blocks.Block) []*store.MenuItem {
	if rc.c == nil || !s.golylangOn() {
		return nil
	}
	a := pllBlockArgs(b)
	dropdown := a.Dropdown
	var out []*store.MenuItem
	var current *store.MenuItem
	for _, it := range s.pllSwitcherItems(rc.c, rc.q, a) {
		label := ""
		if a.ShowNames || !a.ShowFlags || it.Lang.FlagEmoji() == "" {
			label = it.Label
		}
		if a.ShowFlags && it.Lang.FlagEmoji() != "" {
			if label != "" {
				label = " " + label
			}
			label = it.Lang.FlagEmoji() + label
		}
		pllMarkKnown(rc.c, label, "") // a name, not a text of the page
		m := &store.MenuItem{Label: label, URL: it.URL, Classes: it.Classes, Lang: it.Lang.W3C()}
		if it.Current && dropdown {
			current = m
			continue
		}
		out = append(out, m)
	}
	if !dropdown || len(out) == 0 {
		return out
	}
	if current == nil { // the current language is hidden: the first one opens the list
		current, out = out[0], out[1:]
	}
	current.Children = out
	return []*store.MenuItem{current}
}

// pllBlockEditorScript registers the switcher blocks in the editor whose script handle is given.
func (s *Server) pllBlockEditorScript(c *gin.Context, handle string) {
	if !s.golylangOn() {
		return
	}
	langs := s.pllActiveLanguages(c)
	if len(langs) == 0 {
		return
	}
	names := make([]string, len(langs))
	for i, l := range langs {
		names[i] = l.Name
	}
	texts := map[string]string{}
	for _, t := range pllSwitcherBlockTexts {
		texts[t] = s.__(c, t)
	}
	raw, _ := json.Marshal(names)
	rawTexts, _ := json.Marshal(texts)
	s.pageAssets(c).AddInline(handle, "window.pllLanguageNames = "+string(raw)+";\nwindow.pllSwitcherTexts = "+string(rawTexts)+";\n"+pllSwitcherBlockScript)
}

// pllSwitcherBlockTexts are the texts of pllSwitcherBlockScript.
var pllSwitcherBlockTexts = []string{
	"Language switcher", "Language switcher settings", "Add a language switcher to allow your visitors to select their preferred language.",
	"Displays as a dropdown", "Displays language names", "Displays flags", "Forces link to front page", "Hides the current language", "Hides languages with no translation",
}

// pllSwitcherBlockScript registers the blocks in the editors (inserter, sidebar settings).
const pllSwitcherBlockScript = `( function() {
	if ( ! window.wp || ! wp.blocks || wp.blocks.getBlockType( 'polylang/language-switcher' ) ) { return; }
	var el = wp.element.createElement, texts = window.pllSwitcherTexts || {}, __ = function( t ) { return texts[ t ] || t; }, ToggleControl = wp.components.ToggleControl, PanelBody = wp.components.PanelBody;
	var Inspector = ( wp.blockEditor || wp.editor ).InspectorControls;
	var opts = [ [ 'dropdown', __( 'Displays as a dropdown' ) ], [ 'show_names', __( 'Displays language names' ) ], [ 'show_flags', __( 'Displays flags' ) ],
		[ 'force_home', __( 'Forces link to front page' ) ], [ 'hide_current', __( 'Hides the current language' ) ], [ 'hide_if_no_translation', __( 'Hides languages with no translation' ) ] ];
	var attributes = {};
	opts.forEach( function( o ) { attributes[ o[0] ] = { type: 'boolean', default: o[0] === 'show_names' }; } );
	function edit( inMenu ) {
		return function( props ) {
			var controls = opts.map( function( o ) {
				return el( ToggleControl, { key: o[0], label: o[1], checked: !! props.attributes[ o[0] ], __nextHasNoMarginBottom: true, onChange: function( v ) { var a = {}; a[ o[0] ] = v; props.setAttributes( a ); } } );
			} );
			var names = window.pllLanguageNames || [];
			if ( props.attributes.dropdown ) { names = names.slice( 0, 1 ).map( function( n ) { return n + ' ▾'; } ); }
			var bp = wp.blockEditor.useBlockProps( { className: inMenu ? 'wp-block-navigation-item' : '', translate: 'no', style: { display: 'flex', flexWrap: 'wrap', gap: inMenu ? 'inherit' : '.25em 1em' } } );
			return el( 'div', bp, el( Inspector, null, el( PanelBody, { title: __( 'Language switcher settings' ) }, controls ) ),
				names.map( function( n ) { return el( 'span', { key: n, className: inMenu ? 'wp-block-navigation-item__label' : undefined }, n ); } ) );
		};
	}
	function register( name, more ) {
		wp.blocks.registerBlockType( name, Object.assign( {
			apiVersion: 3, title: __( 'Language switcher' ), description: __( 'Add a language switcher to allow your visitors to select their preferred language.' ),
			icon: 'translation', attributes: attributes, supports: { html: false }, save: function() { return null; }
		}, more ) );
	}
	register( 'polylang/language-switcher', { category: 'widgets', edit: edit( false ) } );
	register( 'polylang/navigation-language-switcher', { category: 'design', parent: [ 'core/navigation' ], edit: edit( true ) } );
} )();`
