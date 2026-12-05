<?php
/**
 * Writes the WordPress reference output of the FSE parity cases (internal/fseref/cases): what WordPress
 * itself renders for a block theme, so the Go port (global styles, block supports, block templates) can be
 * compared with it 1:1.
 *
 *   php tools/fse-reference/reference.php <wordpress dir> <theme dir>[,<theme dir>…] <cases dir> [case]
 *
 * The theme dirs are block themes by directory name (twentytwentyfive 1.5, twentytwentyfour 1.6,
 * twentytwentythree 1.7, …); a case renders with the theme its fixture names ("theme", default
 * twentytwentyfive), which must be one of them.
 *
 * Every case is a directory with a fixture.json (see internal/fseref/README.md). Each case runs in its own
 * PHP process (wp_unique_id counters, static caches and enqueued styles start over), with a database stub:
 * the fixture's options, posts, users and post meta are served from WordPress' object cache and the
 * posts_pre_query / pre_option_* filters, never from a database. Outputs, next to fixture.json:
 *
 *   want.html         kind "blocks": do_blocks() of the markup. kind "template": the template's HTML
 *                     (<div class="wp-site-blocks">…</div>, what get_the_block_template_html() returns).
 *                     kind "stylesheet": not written.
 *   want.styles.json  the inline styles WordPress enqueued for the page, by handle (global-styles,
 *                     core-block-supports, block-style-variation-styles, …), unminified as WordPress
 *                     prints them; "_enqueued" lists every enqueued style handle (inline or not).
 *   want.page.html    kind "template": the whole document (informational: the head differs in Pursae).
 *
 * WordPress' version is recorded in want.styles.json ("_wordpress"); regenerate every case when the bundled
 * WordPress (web/wp-includes/js/dist) is upgraded.
 */

error_reporting( E_ALL & ~E_DEPRECATED & ~E_NOTICE & ~E_WARNING );
// PHP messages (the database stub makes a few writes fail, e.g. the navigation fallback's wp_navigation
// post) go to stderr, never into the reference output.
ini_set( 'display_errors', 'stderr' );
if ( $argc < 4 ) {
	fwrite( STDERR, "usage: php reference.php <wordpress dir> <theme dir>[,<theme dir>...] <cases dir> [case]\n" );
	exit( 1 );
}
list( , $wp_dir, $theme_arg, $cases_dir ) = $argv;
$case       = $argc >= 5 ? $argv[4] : '';
$theme_dirs = array_values( array_filter( explode( ',', $theme_arg ), 'strlen' ) );
foreach ( array_merge( array( $wp_dir, $cases_dir ), $theme_dirs ) as $dir ) {
	if ( ! is_dir( $dir ) ) {
		fwrite( STDERR, "not a directory: $dir\n" );
		exit( 1 );
	}
}
$wp_dir    = rtrim( realpath( $wp_dir ), '/' ) . '/';
$themes    = array(); // directory name => path
foreach ( $theme_dirs as $dir ) {
	$dir                       = rtrim( realpath( $dir ), '/' );
	$themes[ basename( $dir ) ] = $dir;
}
$cases_dir = rtrim( realpath( $cases_dir ), '/' );

if ( '' === $case ) {
	// Driver: one child process per case, sequentially (they share the temp wp-content directory).
	$failed = 0;
	foreach ( glob( $cases_dir . '/*/fixture.json' ) as $fixture ) {
		$name = basename( dirname( $fixture ) );
		$cmd  = escapeshellarg( PHP_BINARY ) . ' ' . escapeshellarg( __FILE__ ) . ' ' . escapeshellarg( $wp_dir ) . ' '
			. escapeshellarg( implode( ',', $themes ) ) . ' ' . escapeshellarg( $cases_dir ) . ' ' . escapeshellarg( $name ) . ' 2>&1';
		exec( $cmd, $out, $code );
		echo $name, ': ', 0 === $code ? 'ok' : 'FAILED', "\n";
		if ( 0 !== $code ) {
			echo '  ', implode( "\n  ", $out ), "\n";
			$failed++;
		}
		$out = array();
	}
	exit( $failed ? 1 : 0 );
}

$case_dir = $cases_dir . '/' . $case;
$fixture  = json_decode( file_get_contents( $case_dir . '/fixture.json' ), true );
if ( ! is_array( $fixture ) ) {
	fwrite( STDERR, "$case: fixture.json is not valid JSON\n" );
	exit( 1 );
}
$kind = isset( $fixture['kind'] ) ? $fixture['kind'] : '';
if ( ! in_array( $kind, array( 'stylesheet', 'blocks', 'template' ), true ) ) {
	fwrite( STDERR, "$case: kind must be stylesheet, blocks or template\n" );
	exit( 1 );
}
if ( empty( $fixture['theme'] ) ) {
	$fixture['theme'] = 'twentytwentyfive';
}
if ( ! isset( $themes[ $fixture['theme'] ] ) ) {
	fwrite( STDERR, "$case: theme {$fixture['theme']} is not among the theme dirs\n" );
	exit( 1 );
}
$GLOBALS['fseref_fixture'] = $fixture;

// A wp-content directory in the temp dir: the themes (symlinked), the database stub and the fixture plugin.
$content = sys_get_temp_dir() . '/pursae-fse-reference';
@mkdir( $content . '/themes', 0777, true );
@mkdir( $content . '/mu-plugins', 0777, true );
foreach ( glob( $content . '/themes/*' ) as $link ) {
	@unlink( $link );
}
foreach ( $themes as $name => $dir ) {
	symlink( $dir, $content . '/themes/' . $name );
}
copy( dirname( __DIR__ ) . '/twentytwentyfive/stub-db.php', $content . '/db.php' );
copy( __DIR__ . '/fixture-plugin.php', $content . '/mu-plugins/fixture.php' );

$_SERVER['HTTP_HOST']      = 'example.test';
$_SERVER['REQUEST_URI']    = isset( $fixture['request']['path'] ) ? $fixture['request']['path'] : '/';
$_SERVER['SERVER_NAME']    = 'example.test';
$_SERVER['SERVER_PORT']    = '80';
$_SERVER['REQUEST_METHOD'] = 'GET';
define( 'ABSPATH', $wp_dir );
define( 'WP_CONTENT_DIR', $content );
define( 'WP_CONTENT_URL', 'http://example.test/wp-content' );
define( 'WP_SITEURL', 'http://example.test' );
define( 'WP_HOME', 'http://example.test' );
define( 'DB_NAME', 'x' );
define( 'DB_USER', 'x' );
define( 'DB_PASSWORD', 'x' );
define( 'DB_HOST', 'x' );
define( 'DB_CHARSET', 'utf8mb4' );
define( 'DB_COLLATE', '' );
define( 'WP_DEBUG', false );
define( 'SCRIPT_DEBUG', false );
define( 'WP_USE_THEMES', 'template' === $kind );
define( 'DISABLE_WP_CRON', true );
$table_prefix = 'wp_';

require ABSPATH . 'wp-settings.php';

/** fseref_styles returns the inline styles enqueued so far, by handle. */
function fseref_styles() {
	wp_enqueue_stored_styles();
	$queue = wp_styles()->queue;
	sort( $queue );
	$out = array( '_wordpress' => $GLOBALS['wp_version'], '_enqueued' => implode( ' ', $queue ) );
	foreach ( wp_styles()->registered as $handle => $dep ) {
		$after = wp_styles()->get_data( $handle, 'after' );
		if ( $after && in_array( $handle, wp_styles()->queue, true ) ) {
			$out[ $handle ] = implode( "\n", (array) $after );
		}
	}
	ksort( $out );
	return $out;
}

function fseref_write( $file, $data ) {
	if ( false === file_put_contents( $file, $data ) ) {
		fwrite( STDERR, "cannot write $file\n" );
		exit( 1 );
	}
}

switch ( $kind ) {
	case 'stylesheet':
		wp_enqueue_global_styles();
		break;

	case 'blocks':
		$GLOBALS['fseref_html'] = do_blocks( $fixture['markup'] );
		wp_enqueue_global_styles();
		// A page enqueues the section styles at wp_enqueue_scripts; there is none here.
		wp_enqueue_block_style_variation_styles();
		break;

	case 'template':
		// What wp-blog-header.php does, minus the redirects (they would exit).
		remove_action( 'template_redirect', 'redirect_canonical' );
		remove_action( 'template_redirect', 'wp_redirect_admin_locations', 1000 );
		// template-canvas.php prints wp_body_open(), get_the_block_template_html() and wp_footer() in
		// this order: markers around the template's HTML cut it out of the document.
		add_action( 'wp_body_open', function () { echo '<!--fseref:start-->'; }, PHP_INT_MAX );
		add_action( 'wp_footer', function () { echo '<!--fseref:end-->'; }, -PHP_INT_MAX );
		$query = array();
		if ( ! empty( $fixture['request']['query'] ) ) {
			$query = $fixture['request']['query'];
		}
		wp( $query );
		ob_start();
		require ABSPATH . WPINC . '/template-loader.php';
		$page  = ob_get_clean();
		$start = strpos( $page, '<!--fseref:start-->' );
		$end   = strpos( $page, '<!--fseref:end-->' );
		if ( false === $start || false === $end ) {
			fwrite( STDERR, "$case: the page is not a block template page\n" );
			exit( 1 );
		}
		$GLOBALS['fseref_html'] = trim( substr( $page, $start + 19, $end - $start - 19 ) ) . "\n";
		$page                   = str_replace( array( '<!--fseref:start-->', '<!--fseref:end-->' ), '', $page );
		fseref_write( $case_dir . '/want.page.html', $page );
		break;
}

if ( isset( $GLOBALS['fseref_html'] ) ) {
	fseref_write( $case_dir . '/want.html', $GLOBALS['fseref_html'] );
}
fseref_write( $case_dir . '/want.styles.json', json_encode( fseref_styles(), JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE ) . "\n" );
exit( 0 );
