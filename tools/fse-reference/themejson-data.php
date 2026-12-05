<?php
/**
 * Writes the WordPress data the Go port of WP_Theme_JSON (internal/themejson) starts from:
 *
 *   internal/themejson/data/blocks-metadata.json
 *       WP_Theme_JSON::get_blocks_metadata() for the core blocks alone (no theme active): every block's
 *       CSS selector, feature selectors, element selectors, duotone selector, style variation selectors
 *       and custom states, as WordPress computes them from block.json.
 *   web/themes/twentytwentyfive/theme-json/base.json
 *       WP_Theme_JSON_Resolver::get_merged_data( 'theme' )->get_raw_data() with Twenty Twenty-Five
 *       active: the default (wp-includes/theme.json), blocks (block.json) and theme (theme.json and its
 *       block style variation partials) origins merged, presets keyed by origin. The user origin (what the
 *       Site Editor saves) is merged on top of it at run time.
 *   web/themes/twentytwentyfive/theme-json/block-styles.json
 *       The block style variations Twenty Twenty-Five registers (functions.php, styles/blocks,
 *       styles/sections): block name → variation names.
 *
 *   php tools/fse-reference/themejson-data.php <wordpress dir> <twentytwentyfive dir> <repo dir>
 *   php tools/fse-reference/themejson-data.php <wordpress dir> <twentytwentyfive dir> <repo dir> --core   (internal)
 */

error_reporting( E_ALL & ~E_DEPRECATED & ~E_NOTICE & ~E_WARNING );
ini_set( 'display_errors', 'stderr' );
if ( $argc < 4 ) {
	fwrite( STDERR, "usage: php themejson-data.php <wordpress dir> <twentytwentyfive dir> <repo dir>\n" );
	exit( 1 );
}
list( , $wp_dir, $theme_dir, $repo ) = $argv;
$core_only = $argc >= 5 && '--core' === $argv[4];
$wp_dir    = rtrim( realpath( $wp_dir ), '/' ) . '/';
$theme_dir = rtrim( realpath( $theme_dir ), '/' );
$repo      = rtrim( realpath( $repo ), '/' );

$content = sys_get_temp_dir() . '/pursae-themejson-data';
@mkdir( $content . '/themes', 0777, true );
@mkdir( $content . '/mu-plugins', 0777, true );
@unlink( $content . '/themes/twentytwentyfive' );
symlink( $theme_dir, $content . '/themes/twentytwentyfive' );
copy( dirname( __DIR__ ) . '/twentytwentyfive/stub-db.php', $content . '/db.php' );
$theme = $core_only ? 'pursae-no-theme' : 'twentytwentyfive';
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
$dir = $repo . '/web/themes/twentytwentyfive/theme-json';
write_json( $dir . '/block-styles.json', $styles );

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
