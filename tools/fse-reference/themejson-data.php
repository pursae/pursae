<?php
/**
 * Writes the WordPress data the Go port of WP_Theme_JSON (internal/themejson) starts from:
 *
 *   internal/themejson/data/blocks-metadata.json
 *       WP_Theme_JSON::get_blocks_metadata() for the core blocks alone (no theme active): every block's
 *       CSS selector, feature selectors, element selectors, duotone selector, style variation selectors
 *       and custom states, as WordPress computes them from block.json.
 *   web/themes/<slug>/theme-json/base.json
 *       WP_Theme_JSON_Resolver::get_merged_data( 'theme' )->get_raw_data() with the block theme in
 *       <theme dir> active (its slug is the directory's name, e.g. twentytwentyfive): the default (wp-includes/theme.json), blocks (block.json) and theme (theme.json and its
 *       block style variation partials) origins merged, presets keyed by origin. The user origin (what the
 *       Site Editor saves) is merged on top of it at run time.
 *   web/themes/<slug>/theme-json/block-styles.json
 *       The block style variations the theme registers (functions.php, styles/blocks,
 *       styles/sections): block name → variation names.
 *
 * With --assets (the themes rendered only through block templates, e.g. twentytwentyfour), also:
 *
 *   web/themes/<slug>/theme-json/font-faces.css
 *       What wp_print_font_faces() prints for the theme's theme.json fonts, inside <style class='wp-fonts-local'>.
 *   web/themes/<slug>/theme-json/block-style-variations.css
 *       The inline_style of the block style variations functions.php registers (register_block_style).
 *   web/themes/<slug>/patterns.json
 *       The theme's block patterns (patterns/*.php) and pattern categories as /wp/v2/block-patterns
 *       returns them (the pattern PHP is run: translations, theme URLs).
 *   In all three, the theme's assets URL (…/wp-content/themes/<slug>/assets/) becomes "{{theme_uri}}/":
 *   the port serves web/themes/<slug>/assets/ (a copy of the theme's assets/) as the theme's URL.
 *
 *   php tools/fse-reference/themejson-data.php <wordpress dir> <theme dir> <repo dir> [--assets]
 *   php tools/fse-reference/themejson-data.php <wordpress dir> <theme dir> <repo dir> --core   (internal)
 */

error_reporting( E_ALL & ~E_DEPRECATED & ~E_NOTICE & ~E_WARNING );
ini_set( 'display_errors', 'stderr' );
if ( $argc < 4 ) {
	fwrite( STDERR, "usage: php themejson-data.php <wordpress dir> <theme dir> <repo dir> [--assets]\n" );
	exit( 1 );
}
list( , $wp_dir, $theme_dir, $repo ) = $argv;
$core_only = $argc >= 5 && '--core' === $argv[4];
$assets    = $argc >= 5 && '--assets' === $argv[4];
$wp_dir    = rtrim( realpath( $wp_dir ), '/' ) . '/';
$theme_dir = rtrim( realpath( $theme_dir ), '/' );
$repo      = rtrim( realpath( $repo ), '/' );

$content = sys_get_temp_dir() . '/pursae-themejson-data';
@mkdir( $content . '/themes', 0777, true );
@mkdir( $content . '/mu-plugins', 0777, true );
$slug = basename( $theme_dir );
@unlink( $content . '/themes/' . $slug );
symlink( $theme_dir, $content . '/themes/' . $slug );
copy( dirname( __DIR__ ) . '/twentytwentyfive/stub-db.php', $content . '/db.php' );
$theme = $core_only ? 'pursae-no-theme' : $slug;
file_put_contents( $content . '/mu-plugins/options.php', '<?php
foreach ( array( "template" => "' . $theme . '", "stylesheet" => "' . $theme . '", "home" => "http://example.test", "siteurl" => "http://example.test" ) as $k => $v ) {
	add_filter( "pre_option_" . $k, function () use ( $v ) { return $v; } );
}
' );

$_SERVER['HTTP_HOST']      = 'example.test';
$_SERVER['REQUEST_URI']    = '/';
$_SERVER['SERVER_NAME']    = 'example.test';
$_SERVER['REQUEST_METHOD'] = 'GET';
define( 'ABSPATH', $wp_dir );
define( 'WP_CONTENT_DIR', $content );
define( 'WP_CONTENT_URL', 'http://example.test/wp-content' );
define( 'DB_NAME', 'x' );
define( 'DB_USER', 'x' );
define( 'DB_PASSWORD', 'x' );
define( 'DB_HOST', 'x' );
define( 'DB_CHARSET', 'utf8mb4' );
define( 'DB_COLLATE', '' );
define( 'WP_DEBUG', false );
define( 'WP_USE_THEMES', false );
define( 'DISABLE_WP_CRON', true );
$table_prefix = 'wp_';
require ABSPATH . 'wp-settings.php';

function blocks_metadata() {
	// The theme's block style variation partials are registered while the theme data is resolved.
	WP_Theme_JSON_Resolver::get_merged_data( 'theme' );
	$m = new ReflectionMethod( 'WP_Theme_JSON', 'get_blocks_metadata' );
	$m->setAccessible( true );
	$data = $m->invoke( null );
	// The block's supports (block.json), under a "supports" key of their own: global styles read the
	// layout support and the fallback block gap, block supports read the rest.
	foreach ( $data as $name => &$meta ) {
		$type = WP_Block_Type_Registry::get_instance()->get_registered( $name );
		if ( ! empty( $type->supports ) ) {
			$meta['supports'] = $type->supports;
		}
		// The attribute schema (block.json plus the attributes block supports register): types and
		// defaults, for prepare_attributes_for_render.
		if ( ! empty( $type->attributes ) ) {
			$meta['attributes'] = $type->get_attributes();
		}
	}
	unset( $meta );
	return $data;
}

function write_json( $file, $data ) {
	@mkdir( dirname( $file ), 0777, true );
	$json = json_encode( $data, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_PRESERVE_ZERO_FRACTION );
	if ( false === $json || false === file_put_contents( $file, $json . "\n" ) ) {
		fwrite( STDERR, "cannot write $file\n" );
		exit( 1 );
	}
}

if ( $core_only ) {
	echo json_encode( blocks_metadata() );
	exit( 0 );
}

$core = json_decode( shell_exec( escapeshellarg( PHP_BINARY ) . ' ' . escapeshellarg( __FILE__ ) . ' ' . escapeshellarg( $wp_dir ) . ' ' . escapeshellarg( $theme_dir ) . ' ' . escapeshellarg( $repo ) . ' --core' ), true );
if ( ! is_array( $core ) || empty( $core['core/group'] ) ) {
	fwrite( STDERR, "core blocks metadata failed\n" );
	exit( 1 );
}
write_json( $repo . '/internal/themejson/data/blocks-metadata.json', array( '_wordpress' => $GLOBALS['wp_version'], 'blocks' => $core ) );

$with_theme = blocks_metadata();
$styles     = array();
foreach ( $with_theme as $name => $meta ) {
	$have = isset( $core[ $name ]['styleVariations'] ) ? $core[ $name ]['styleVariations'] : array();
	foreach ( isset( $meta['styleVariations'] ) ? $meta['styleVariations'] : array() as $variation => $selector ) {
		if ( ! isset( $have[ $variation ] ) ) {
			$styles[ $name ][] = $variation;
		}
	}
}
ksort( $styles );
$dir = $repo . '/web/themes/' . $slug . '/theme-json';
write_json( $dir . '/block-styles.json', $styles );

// get_default_block_template_types() and get_allowed_block_template_part_areas(), as the Site Editor's
// settings carry them (defaultTemplateTypes, defaultTemplatePartAreas).
$types = array();
foreach ( get_default_block_template_types() as $type_slug => $type ) {
	$type['slug'] = (string) $type_slug;
	$types[]      = $type;
}
write_json( $repo . '/internal/server/defaults/block-template-types.json', array( 'templateTypes' => $types, 'templatePartAreas' => get_allowed_block_template_part_areas() ) );

// WP_Theme_JSON::remove_insecure_properties() of a hostile user origin (no user: edit_css is denied).
$insecure_in = $repo . '/internal/themejson/testdata/insecure-input.json';
if ( file_exists( $insecure_in ) ) {
	$out = WP_Theme_JSON::remove_insecure_properties( json_decode( file_get_contents( $insecure_in ), true ), 'custom' );
	write_json( $repo . '/internal/themejson/testdata/insecure-want.json', $out );
}

$tree = WP_Theme_JSON_Resolver::get_merged_data( 'theme' )->get_raw_data();
write_json( $dir . '/base.json', $tree );
// The theme's style variations (styles/*.json), as GET /wp/v2/global-styles/themes/<theme>/variations
// answers them.
write_json( $dir . '/variations.json', WP_Theme_JSON_Resolver::get_style_variations() );
echo 'blocks ', count( $core ), ', theme block styles ', count( $styles ), ', base.json ', strlen( json_encode( $tree ) ), " bytes\n";

if ( ! $assets ) {
	exit( 0 );
}

// The theme's assets URL, as the port serves it (web/themes/<slug>/assets is the theme's URL).
function theme_uri( $s, $what ) {
	global $slug;
	$s = str_replace( 'http://example.test/wp-content/themes/' . $slug . '/assets/', '{{theme_uri}}/', $s );
	if ( false !== strpos( $s, 'example.test' ) ) {
		preg_match( '#\S*example\.test\S*#', $s, $m );
		fwrite( STDERR, "$what: unexpected URL " . $m[0] . "\n" );
		exit( 1 );
	}
	return $s;
}

ob_start();
wp_print_font_faces();
$faces = trim( ob_get_clean() );
$faces = preg_replace( '#^<style[^>]*>\s*|\s*</style>$#', '', $faces );
file_put_contents( $dir . '/font-faces.css', theme_uri( $faces, 'font faces' ) . "\n" );

$inline = '';
foreach ( WP_Block_Styles_Registry::get_instance()->get_all_registered() as $block => $variations ) {
	foreach ( $variations as $variation ) {
		if ( ! empty( $variation['inline_style'] ) ) {
			$inline .= trim( $variation['inline_style'] ) . "\n";
		}
	}
}
file_put_contents( $dir . '/block-style-variations.css', theme_uri( $inline, 'block style variations' ) );

$patterns   = array();
$controller = new WP_REST_Block_Patterns_Controller();
$request    = new WP_REST_Request( 'GET', '/wp/v2/block-patterns/patterns' );
foreach ( WP_Block_Patterns_Registry::get_instance()->get_all_registered() as $pattern ) {
	if ( 0 !== strpos( $pattern['name'], $slug . '/' ) ) {
		continue;
	}
	$item            = $controller->prepare_item_for_response( $pattern, $request )->get_data();
	$item['content'] = theme_uri( $item['content'], 'pattern ' . $item['name'] );
	$patterns[]      = $item;
}
$categories = array();
$controller = new WP_REST_Block_Pattern_Categories_Controller();
$request    = new WP_REST_Request( 'GET', '/wp/v2/block-patterns/categories' );
foreach ( WP_Block_Pattern_Categories_Registry::get_instance()->get_all_registered() as $category ) {
	if ( 0 === strpos( $category['name'], $slug . '_' ) ) {
		$categories[] = $controller->prepare_item_for_response( $category, $request )->get_data();
	}
}
file_put_contents( dirname( $dir ) . '/patterns.json', json_encode( array( 'categories' => $categories, 'patterns' => $patterns ), JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE ) . "\n" );
echo 'patterns.json ', count( $patterns ), ' patterns, ', count( $categories ), " categories\n";
