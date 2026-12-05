-- The Font Library's post types (create_initial_post_types()): wp_font_family (an installed font
-- family, rest base font-families) and wp_font_face (one of its faces, rest base font-faces, child of
-- the family). Built in and not public; edited with edit_theme_options.
INSERT INTO content_types (slug, name, hierarchical, public, rest_base, is_builtin, supports, labels) VALUES
('wp_font_family', 'Font Families', false, false, 'font-families', true,
 '{"title":true}',
 '{"name":"Font Families","singular_name":"Font Family"}'),
('wp_font_face', 'Font Faces', false, false, 'font-families/(?P<font_family_id>[\d]+)/font-faces', true,
 '{"title":true}',
 '{"name":"Font Faces","singular_name":"Font Face"}')
ON CONFLICT (slug) DO NOTHING;
