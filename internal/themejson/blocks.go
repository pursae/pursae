package themejson

import (
	_ "embed"
	"fmt"
	"sync"
)

// blocks-metadata.json is WP_Theme_JSON::get_blocks_metadata() for the core blocks (plus the block
// supports get_layout_styles reads), written by tools/fse-reference/themejson-data.php.
//
//go:embed data/blocks-metadata.json
var blocksMetadataJSON []byte

// BlockMeta is the metadata of one block type.
type BlockMeta struct {
	Name            string
	Selector        string
	Selectors       *Obj // feature selectors ("root", "typography": {…}, …)
	Elements        *Obj // element → selector
	Duotone         string
	HasDuotone      bool
	StyleVariations *Obj // variation name → selector
	States          *Obj // custom state → selector
	Supports        *Obj // block.json supports
	Attributes      *Obj // attribute schemas (type, enum, default)
}

// Blocks is the block metadata registry, in registration order.
type Blocks struct {
	order []string
	m     map[string]*BlockMeta
}

var (
	coreBlocksOnce sync.Once
	coreBlocks     *Blocks
	coreBlocksErr  error
)

// CoreBlocks returns the metadata of WordPress' core blocks.
func CoreBlocks() (*Blocks, error) {
	coreBlocksOnce.Do(func() {
		root, err := DecodeObj(blocksMetadataJSON)
		if err != nil {
			coreBlocksErr = fmt.Errorf("themejson: blocks metadata: %w", err)
			return
		}
		coreBlocks = &Blocks{m: map[string]*BlockMeta{}}
		list := root.Obj("blocks")
		for _, name := range list.Keys() {
			o := list.Obj(name)
			b := &BlockMeta{Name: name}
			b.Selector, _ = o.Value("selector").(string)
			b.Selectors = o.Obj("selectors")
			b.Elements = o.Obj("elements")
			if d, ok := o.Value("duotone").(string); ok {
				b.Duotone, b.HasDuotone = d, true
			}
			b.StyleVariations = o.Obj("styleVariations")
			b.States = o.Obj("states")
			b.Supports = o.Obj("supports")
			b.Attributes = o.Obj("attributes")
			coreBlocks.order = append(coreBlocks.order, name)
			coreBlocks.m[name] = b
		}
	})
	return coreBlocks, coreBlocksErr
}

// Get returns a block's metadata.
func (b *Blocks) Get(name string) *BlockMeta {
	if b == nil {
		return nil
	}
	return b.m[name]
}

// Names returns the block names in order.
func (b *Blocks) Names() []string { return b.order }

// WithStyleVariations returns a copy of the registry with more block style variations registered
// (register_block_style; a theme's styles/blocks and styles/sections partials): block → names.
func (b *Blocks) WithStyleVariations(variations map[string][]string) *Blocks {
	c := &Blocks{order: b.order, m: make(map[string]*BlockMeta, len(b.m))}
	for k, v := range b.m {
		c.m[k] = v
	}
	for name, list := range variations {
		meta := c.m[name]
		if meta == nil {
			continue
		}
		cp := *meta
		if cp.StyleVariations != nil {
			cp.StyleVariations = cp.StyleVariations.Clone()
		} else {
			cp.StyleVariations = NewObj()
		}
		for _, v := range list {
			if !cp.StyleVariations.Has(v) {
				cp.StyleVariations.Set(v, blockStyleVariationSelector(v, cp.Selector))
			}
		}
		c.m[name] = &cp
	}
	return c
}

// hasSupport is block_has_support( $block_type, $feature, false ) for a top-level feature.
func (m *BlockMeta) hasSupport(feature string) bool {
	if m == nil {
		return false
	}
	v := m.Supports.Value(feature)
	return v == true || isArray(v)
}
