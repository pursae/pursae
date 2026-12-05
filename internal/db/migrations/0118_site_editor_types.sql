-- The Site Editor's post types (create_initial_post_types()): templates and template parts the user
-- edits, the user's global styles, and block navigation menus. Built in and not public; posts
-- reference their type, so the rows must exist before the first such post.
INSERT INTO content_types (slug, name, hierarchical, public, rest_base, is_builtin, supports, labels) VALUES
('wp_template', 'Templates', false, false, 'templates', true,
 '{"title":true,"slug":true,"excerpt":true,"editor":true,"revisions":true,"author":true}',
 '{"name":"Templates","singular_name":"Template","add_new_item":"Add New Template","edit_item":"Edit Template","all_items":"Templates","menu_name":"Templates"}'),
('wp_template_part', 'Template Parts', false, false, 'template-parts', true,
 '{"title":true,"slug":true,"excerpt":true,"editor":true,"revisions":true,"author":true}',
 '{"name":"Template Parts","singular_name":"Template Part","add_new_item":"Add New Template Part","edit_item":"Edit Template Part","all_items":"Template Parts","menu_name":"Template Parts"}'),
('wp_global_styles', 'Global Styles', false, false, 'global-styles', true,
 '{"title":true,"editor":true,"revisions":true}',
 '{"name":"Global Styles","singular_name":"Global Styles"}'),
('wp_navigation', 'Navigation Menus', false, false, 'navigation', true,
 '{"title":true,"editor":true,"revisions":true}',
 '{"name":"Navigation Menus","singular_name":"Navigation Menu","add_new_item":"Add New Navigation Menu","edit_item":"Edit Navigation Menu","all_items":"Navigation Menus","menu_name":"Navigation Menus"}')
ON CONFLICT (slug) DO NOTHING;
