<?php
/**
 * Must-use plugin of tools/fse-reference/reference.php: serves one fixture (internal/fseref/cases/<case>/
 * fixture.json, in $GLOBALS['fseref_fixture']) to WordPress without a database.
 *
 *   options      pre_option_<name>
 *   theme        the active theme (template and stylesheet), default twentytwentyfive
 *   theme_mods   pre_option_theme_mods_<theme>
 *   user_styles  the user origin of the global styles (what the Site Editor's Styles save)
 *   templates    user templates / template parts by slug ({"index": "<markup>", "parts/header": "<markup>"}),
 *                like wp_template / wp_template_part posts edited in the Site Editor
 *   users        the object cache ('users'); user 1 "admin" exists by default
 *   posts        the object cache ('posts') and posts_pre_query; meta in the 'post_meta' cache
 */

$fseref = $GLOBALS['fseref_fixture'];
$fseref_theme = ! empty( $fseref['theme'] ) ? $fseref['theme'] : 'twentytwentyfive';

$options = array_merge(
	array(
		'template'             => $fseref_theme,
		'stylesheet'           => $fseref_theme,
		'blogname'             => 'Site',
		'blogdescription'      => '',
		'home'                 => 'http://example.test',
		'siteurl'              => 'http://example.test',
		'permalink_structure'  => '/%postname%/',
		'show_on_front'        => 'posts',
		'posts_per_page'       => 10,
		'date_format'          => 'F j, Y',
		'time_format'          => 'g:i a',
		'timezone_string'      => 'UTC',
		'gmt_offset'           => 0,
		'start_of_week'        => 1,
		'default_comment_status' => 'closed',
		'comment_registration' => 0,
		'thread_comments'      => 1,
		'page_comments'        => 0,
		'rewrite_rules'        => '',
	),
	isset( $fseref['options'] ) ? $fseref['options'] : array()
);
foreach ( $options as $name => $value ) {
	add_filter( 'pre_option_' . $name, function () use ( $value ) { return $value; } );
}
$mods = isset( $fseref['theme_mods'] ) ? $fseref['theme_mods'] : array();
add_filter( 'pre_option_theme_mods_' . $fseref_theme, function () use ( $mods ) { return $mods; } );

// User global styles.
if ( ! empty( $fseref['user_styles'] ) ) {
	$user = $fseref['user_styles'];
	add_filter( 'wp_theme_json_data_user', function ( $data ) use ( $user ) {
		return $data->update_with( array_merge( array( 'version' => 3 ), $user ) );
	} );
}

// User templates and template parts: the theme's file template with the user's content, source custom.
$templates = isset( $fseref['templates'] ) ? $fseref['templates'] : array();
$fseref_custom = function ( $template ) use ( $templates ) {
	if ( ! $template instanceof WP_Block_Template ) {
		return $template;
	}
	$key = ( 'wp_template_part' === $template->type ? 'parts/' : '' ) . $template->slug;
	if ( isset( $templates[ $key ] ) ) {
		$template          = clone $template;
		$template->content = $templates[ $key ];
		$template->source  = 'custom';
	}
	return $template;
};
add_filter( 'get_block_templates', function ( $list ) use ( $fseref_custom ) {
	return array_map( $fseref_custom, $list );
} );
add_filter( 'get_block_template', $fseref_custom );
add_filter( 'get_block_file_template', $fseref_custom );

// Users.
$users = isset( $fseref['users'] ) ? $fseref['users'] : array();
if ( ! isset( $users[0] ) ) {
	array_unshift( $users, array( 'ID' => 1, 'user_login' => 'admin', 'display_name' => 'admin' ) );
}
foreach ( $users as $u ) {
	$u = (object) array_merge(
		array( 'user_pass' => '', 'user_nicename' => $u['user_login'], 'user_email' => $u['user_login'] . '@example.test',
			'user_url' => '', 'user_registered' => '2026-01-01 00:00:00', 'user_activation_key' => '', 'user_status' => 0 ),
		$u
	);
	wp_cache_add( $u->ID, $u, 'users' );
	wp_cache_add( $u->user_login, $u->ID, 'userlogins' );
	wp_cache_add( $u->user_nicename, $u->ID, 'userslugs' );
	wp_cache_add( $u->ID, array( 'nickname' => array( $u->display_name ), 'wp_capabilities' => array( serialize( array( 'administrator' => true ) ) ) ), 'user_meta' );
}

// Posts.
$GLOBALS['fseref_posts'] = array();
foreach ( isset( $fseref['posts'] ) ? $fseref['posts'] : array() as $p ) {
	$date = isset( $p['post_date'] ) ? $p['post_date'] : '2026-12-05 10:00:00';
	$p    = array_merge(
		array(
			'post_author' => 1, 'post_date' => $date, 'post_date_gmt' => $date, 'post_content' => '', 'post_title' => '',
			'post_excerpt' => '', 'post_status' => 'publish', 'comment_status' => 'closed', 'ping_status' => 'closed',
			'post_password' => '', 'post_name' => '', 'to_ping' => '', 'pinged' => '', 'post_modified' => $date,
			'post_modified_gmt' => $date, 'post_content_filtered' => '', 'post_parent' => 0, 'guid' => '', 'menu_order' => 0,
			'post_type' => 'post', 'post_mime_type' => '', 'comment_count' => 0, 'filter' => 'raw',
		),
		$p
	);
	$meta = isset( $p['meta'] ) ? $p['meta'] : array();
	unset( $p['meta'] );
	if ( '' === $p['guid'] ) {
		$p['guid'] = 'http://example.test/?p=' . $p['ID'];
	}
	$post = new WP_Post( (object) $p );
	wp_cache_add( $post->ID, $post, 'posts' );
	$m = array();
	foreach ( $meta as $k => $v ) {
		$m[ $k ] = array( is_scalar( $v ) ? (string) $v : serialize( $v ) );
	}
	wp_cache_add( $post->ID, $m, 'post_meta' );
	foreach ( array( 'category', 'post_tag', 'post_format', 'wp_theme', 'wp_template_part_area' ) as $tax ) {
		wp_cache_add( $post->ID, array(), $tax . '_relationships' );
	}
	$GLOBALS['fseref_posts'][ $post->ID ] = $post;
}

// Post rows the object cache loses (clean_post_cache() after the stub's failed writes) are read back from
// the fixture: WP_Post::get_instance() falls back to "SELECT * FROM wp_posts WHERE ID = …".
class Fseref_WPDB extends Fake_WPDB {
	public function get_row( $query = null, $output = OBJECT, $y = 0 ) {
		if ( $query && preg_match( '/FROM\s+\S*posts\s+WHERE\s+ID\s*=\s*(\d+)/i', $query, $m ) && isset( $GLOBALS['fseref_posts'][ (int) $m[1] ] ) ) {
			$this->query( $query );
			return (object) get_object_vars( $GLOBALS['fseref_posts'][ (int) $m[1] ] );
		}
		return parent::get_row( $query, $output, $y );
	}

	// get_adjacent_post(): "SELECT p.ID FROM wp_posts AS p WHERE (p.post_date < '…' OR (p.post_date = '…' AND
	// p.ID < N)) AND p.post_type = 'post' AND p.post_status = 'publish' ORDER BY p.post_date DESC, p.ID DESC
	// LIMIT 1", answered from the fixture's posts.
	public function get_var( $query = null, $x = 0, $y = 0 ) {
		if ( $query && preg_match( "/SELECT p\\.ID FROM \\S+ AS p .*WHERE \\(p\\.post_date ([<>]) '([^']+)' OR \\(p\\.post_date = '[^']+' AND p\\.ID [<>] (\\d+)\\)\\) AND p\\.post_type = '([^']+)'/s", $query, $m ) ) {
			$this->query( $query );
			$before = '<' === $m[1];
			$list   = array();
			foreach ( $GLOBALS['fseref_posts'] as $post ) {
				if ( $post->post_type !== $m[4] || 'publish' !== $post->post_status ) {
					continue;
				}
				$cmp = strcmp( $post->post_date, $m[2] );
				if ( 0 === $cmp ) {
					$cmp = $post->ID - (int) $m[3];
				}
				if ( $before ? $cmp < 0 : $cmp > 0 ) {
					$list[] = $post;
				}
			}
			usort( $list, function ( $a, $b ) use ( $before ) {
				$c = strcmp( $a->post_date, $b->post_date );
				$c = 0 === $c ? $a->ID - $b->ID : $c;
				return $before ? -$c : $c;
			} );
			return $list ? (string) $list[0]->ID : null;
		}
		return parent::get_var( $query, $x, $y );
	}
}
$fseref_db = new Fseref_WPDB();
$fseref_db->set_prefix( $GLOBALS['wpdb']->prefix );
$GLOBALS['wpdb'] = $fseref_db;

// Queries: answered from the fixture's posts.
$GLOBALS['fseref_found'] = array();
add_filter( 'posts_pre_query', function ( $posts, $q ) {
	$types = $q->get( 'post_type' );
	if ( ! $types ) {
		$types = ( $q->is_page || $q->get( 'page_id' ) || $q->get( 'pagename' ) ) ? 'page' : 'post';
	}
	if ( 'any' === $types ) {
		$types = array( 'post', 'page' );
	}
	$types  = (array) $types;
	$status = $q->get( 'post_status' );
	$status = $status ? (array) $status : array( 'publish' );
	$ids    = array_filter( array( (int) $q->get( 'p' ), (int) $q->get( 'page_id' ) ) );
	$in     = (array) $q->get( 'post__in' );
	$out    = (array) $q->get( 'post__not_in' );
	$name   = $q->get( 'name' ) ? $q->get( 'name' ) : $q->get( 'pagename' );
	$list   = array();
	foreach ( $GLOBALS['fseref_posts'] as $post ) {
		if ( ! in_array( $post->post_type, $types, true ) || ( ! in_array( 'any', $status, true ) && ! in_array( $post->post_status, $status, true ) ) ) {
			continue;
		}
		if ( ( $ids && ! in_array( $post->ID, $ids, true ) ) || ( $in && ! in_array( $post->ID, array_map( 'intval', $in ), true ) )
			|| in_array( $post->ID, array_map( 'intval', $out ), true ) || ( $name && basename( $name ) !== $post->post_name ) ) {
			continue;
		}
		$list[] = $post;
	}
	$order = strtoupper( $q->get( 'order' ) ? $q->get( 'order' ) : 'DESC' );
	usort( $list, function ( $a, $b ) use ( $order ) {
		$c = strcmp( $a->post_date, $b->post_date );
		if ( 0 === $c ) {
			$c = $a->ID - $b->ID;
		}
		return 'ASC' === $order ? $c : -$c;
	} );
	if ( $q->get( 'post__in' ) && 'post__in' === $q->get( 'orderby' ) ) {
		$pos = array_flip( array_map( 'intval', $in ) );
		usort( $list, function ( $a, $b ) use ( $pos ) { return $pos[ $a->ID ] - $pos[ $b->ID ]; } );
	}
	$GLOBALS['fseref_found'][ spl_object_id( $q ) ] = count( $list );
	$per = (int) $q->get( 'posts_per_page' );
	if ( $per > 0 && ! $q->is_singular ) {
		$offset = $q->get( 'offset' ) !== '' && null !== $q->get( 'offset' ) ? (int) $q->get( 'offset' ) : ( max( 1, (int) $q->get( 'paged' ) ) - 1 ) * $per;
		$list   = array_slice( $list, $offset, $per );
	}
	if ( 'ids' === $q->get( 'fields' ) ) {
		return wp_list_pluck( $list, 'ID' );
	}
	return $list;
}, 10, 2 );
add_filter( 'found_posts', function ( $found, $q ) {
	$id = spl_object_id( $q );
	return isset( $GLOBALS['fseref_found'][ $id ] ) ? $GLOBALS['fseref_found'][ $id ] : $found;
}, 10, 2 );
