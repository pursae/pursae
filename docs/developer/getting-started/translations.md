---
title: Translations
description: Where the translated texts of the admin and the site come from, and how to add or correct one.
weight: 60
section: getting-started
---

# Translations

Pursae writes its pages in English and translates the finished HTML. A text is looked up in this order;
the first translation found is shown:

1. Corrections: entries of `web/languages/wpgo-<locale>.json` whose key starts with `!`.
2. The language packs of WordPress.org for WordPress, WooCommerce and the plugins Pursae replaces. They
   are downloaded when a language is installed, so the wording matches what people know from WordPress.
3. The other entries of `web/languages/wpgo-<locale>.json`, Pursae's own texts.
4. Without a translation the English text stays.

## Writing entries

| Entry | Meaning |
|---|---|
| `"Create backup": "Yedek oluştur"` | one text, exactly as it is shown |
| `"%s in memory": "Bellekte %s"` | a text with a value in it; it needs at least four fixed letters |
| `"%1$s to %2$s": "…"` | numbered values, needed when the order changes. Use the same numbers in key and translation |
| `"%s file": ["%s dosya", "%s dosya"]` | singular and plural |
| `"!Rename": "Yeniden adlandır"` | corrects a pack: an entry that starts with `!` wins over every language pack |

- Write a sentence with inline markup (`<strong>`, `<a>`, `<code>`) as one entry, tags included.
- A text of which only some words are known stays in English. Add the whole sentence.
- Names and content typed by people must not be translated: mark them with `translate="no"`.
- In Go code use the user's catalogue for admin texts and the page's catalogue for the site.

## Tests

- `go test ./internal/i18n` checks that key and translation hold the same values and tags, and that every
  key of `wpgo-de_DE.json` exists in all languages.
- `TestOwnScreensInTurkish` (`internal/server`) opens Pursae's own admin screens in Turkish and fails on
  a sentence without a translation. Sentences that come from a WordPress pack are listed in
  `internal/server/testdata/i18n_pack_sentences.txt`.
