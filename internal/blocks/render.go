package blocks

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// RenderFunc renders a dynamic block. content is the already rendered inner HTML.
type RenderFunc func(ctx context.Context, b *Block, content string) string

var (
	mu      sync.RWMutex
	dynamic = map[string]RenderFunc{}
)

// RegisterDynamic registers a server-side renderer, like register_block_type() with render_callback.
func RegisterDynamic(name string, fn RenderFunc) {
	mu.Lock()
	dynamic[name] = fn
	mu.Unlock()
}

var raw = map[string]RenderFunc{}

// FallbackFunc renders a block no renderer is registered for; ok false keeps the saved HTML.
type FallbackFunc func(ctx context.Context, b *Block, content string) (html string, ok bool)

var fallback FallbackFunc

// SetFallback installs the renderer of blocks registered at run time (Wasm plugin blocks).
func SetFallback(fn FallbackFunc) {
	mu.Lock()
	fallback = fn
	mu.Unlock()
}

// RegisterContainer registers a renderer that renders its own inner blocks (RenderInner), for blocks
// like core/post-template that render their children once per item with different context. The
// RenderFunc receives empty content.
func RegisterContainer(name string, fn RenderFunc) {
	mu.Lock()
	raw[name] = fn
	mu.Unlock()
}

// RenderInner renders the inner blocks and inner HTML of b (what RenderBlock passes as content).
func RenderInner(ctx context.Context, b *Block) string {
	return renderInner(ctx, b, depthFrom(ctx))
}

func renderInner(ctx context.Context, b *Block, depth int) string {
	var sb strings.Builder
	inner := 0
	for _, chunk := range b.InnerContent {
		if chunk != nil {
			sb.WriteString(*chunk)
			continue
		}
		if inner < len(b.InnerBlocks) {
			sb.WriteString(renderBlock(ctx, b.InnerBlocks[inner], depth))
		}
		inner++
	}
	return sb.String()
}

// depthKey carries the nesting depth into container renderers, so RenderInner continues the count.
type depthKey struct{}

func depthFrom(ctx context.Context) int {
	d, _ := ctx.Value(depthKey{}).(int)
	return d
}

// DynamicNames lists the block names that have a server-side renderer, sorted.
func DynamicNames() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(dynamic)+len(raw))
	for n, render := range dynamic {
		if render != nil {
			out = append(out, n)
		}
	}
	for n, render := range raw {
		if render != nil && dynamic[n] == nil {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// IsDynamic reports whether a server-side renderer is registered for a block name.
func IsDynamic(name string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return dynamic[name] != nil || raw[name] != nil
}

// Render is do_blocks(): freeform HTML is emitted as is, static blocks emit
// their saved markup and dynamic blocks call their renderer.
func Render(ctx context.Context, content string) string {
	if !HasBlocks(content) && (!strings.Contains(content, "<!--") || !strings.Contains(content, "wp:")) {
		return content
	}
	ctx = withDefaultSupports(ctx)
	var sb strings.Builder
	depth := depthFrom(ctx)
	for _, b := range Parse(content) {
		sb.WriteString(renderBlock(ctx, b, depth))
	}
	return sb.String()
}

// RenderBlock is render_block() for a single parsed block.
func RenderBlock(ctx context.Context, b *Block) string {
	return renderBlock(withDefaultSupports(ctx), b, depthFrom(ctx))
}

// renderBlock renders b at nesting depth depth (0 for a top-level block). A tree deeper than
// MaxDepth (Parse never builds one, but trees can come from elsewhere) renders its blocks past the
// limit as their own HTML without inner blocks instead of recursing further.
func renderBlock(ctx context.Context, b *Block, depth int) string {
	if depth >= MaxDepth {
		return b.InnerHTML
	}
	sup, _ := ctx.Value(supportsKey{}).(Supports)
	if sup == nil || b.BlockName == nil {
		return renderBlockInner(ctx, b, depth)
	}
	b = sup.Prepare(ctx, b)
	return sup.Finish(ctx, b, renderBlockInner(ctx, b, depth))
}

func renderBlockInner(ctx context.Context, b *Block, depth int) string {
	if b.BlockName != nil {
		mu.RLock()
		rf := raw[*b.BlockName]
		mu.RUnlock()
		if rf != nil {
			return rf(context.WithValue(ctx, depthKey{}, depth+1), b, "")
		}
	}
	content := renderInner(ctx, b, depth+1)
	if b.BlockName == nil {
		return content
	}
	mu.RLock()
	fn := dynamic[*b.BlockName]
	mu.RUnlock()
	if fn != nil {
		return fn(ctx, b, content)
	}
	mu.RLock()
	fb := fallback
	mu.RUnlock()
	if fb != nil && !strings.HasPrefix(*b.BlockName, "core/") {
		if out, ok := fb(ctx, b, content); ok {
			return out
		}
	}
	return content
}

// Supports are the block supports of a render: WordPress' render_block_data and render_block filters
// that every block passes through (layout, elements, block style variations, …).
type Supports interface {
	// Prepare runs before the block renders (render_block_data). It returns the block to render, a
	// copy when it changes the attributes (parsed trees may be shared).
	Prepare(ctx context.Context, b *Block) *Block
	// Finish runs on the rendered HTML (render_block).
	Finish(ctx context.Context, b *Block, html string) string
}

type supportsKey struct{}

var defaultSupports func() Supports

// SetDefaultSupports installs the block supports of renders that bring none (a render outside a page:
// WordPress applies block supports to every do_blocks()); f returns fresh state per render.
func SetDefaultSupports(f func() Supports) {
	mu.Lock()
	defaultSupports = f
	mu.Unlock()
}

func withDefaultSupports(ctx context.Context) context.Context {
	if ctx.Value(supportsKey{}) != nil {
		return ctx
	}
	mu.RLock()
	f := defaultSupports
	mu.RUnlock()
	if f == nil {
		return ctx
	}
	if s := f(); s != nil {
		return context.WithValue(ctx, supportsKey{}, s)
	}
	return ctx
}

// WithSupports returns a context whose block renders pass through s.
func WithSupports(ctx context.Context, s Supports) context.Context {
	return context.WithValue(ctx, supportsKey{}, s)
}

// Serialize writes blocks back to the delimited format (serialize_blocks()).
func Serialize(blocks []*Block) string {
	var sb strings.Builder
	for _, b := range blocks {
		serialize(&sb, b)
	}
	return sb.String()
}

func serialize(sb *strings.Builder, b *Block) {
	if b.BlockName == nil {
		sb.WriteString(b.InnerHTML)
		return
	}
	name := strings.TrimPrefix(*b.BlockName, "core/")
	sb.WriteString("<!-- wp:" + name + " ")
	if len(b.Attrs) > 0 {
		sb.WriteString(SerializeAttrs(b.Attrs) + " ")
	}
	if len(b.InnerContent) == 0 {
		sb.WriteString("/-->")
		return
	}
	sb.WriteString("-->")
	inner := 0
	for _, chunk := range b.InnerContent {
		if chunk != nil {
			sb.WriteString(*chunk)
			continue
		}
		if inner < len(b.InnerBlocks) {
			serialize(sb, b.InnerBlocks[inner])
		}
		inner++
	}
	sb.WriteString("<!-- /wp:" + name + " -->")
}

// Matching \\ before \" keeps an escaped backslash immediately preceding a
// closing quote (\\") intact instead of turning the closing quote into \u0022.
var blockAttrReplacer = strings.NewReplacer(`\\`, `\\`, `\"`, `\u0022`, "--", `\u002d\u002d`)

// SerializeAttrs mirrors serializeAttributes() in @wordpress/blocks: JSON with
// characters that could end the HTML comment or confuse the parser escaped.
func SerializeAttrs(attrs map[string]any) string {
	raw, err := json.Marshal(attrs) // already escapes <, > and & as unicode escapes
	if err != nil {
		return "{}"
	}
	return blockAttrReplacer.Replace(string(raw))
}
