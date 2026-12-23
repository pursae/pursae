package server

import (
	"encoding/csv"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/encoding/charmap"

	"wpgo/internal/i18n"
)

// Reading product files that did not come from Pursae in English: WooCommerce writes the column titles
// in the shop's language, spreadsheets in many countries save CSV files with semicolons, and older ones
// in the Windows character set of the country.

// gooCSVTitlesTR are the titles WooCommerce writes in Turkish (translate.wordpress.org, 2026-12) and the
// ones people type themselves.
var gooCSVTitlesTR = map[string][]string{
	"id": {"kimlik"}, "type": {"tür", "ürün türü"}, "sku": {"stok kodu", "stok kodu (sku)", "ürün kodu"}, "name": {"isim", "ad", "adı", "ürün adı", "ürün ismi", "başlık"},
	"published": {"yayımlanmış", "yayınlanmış", "yayımlandı", "yayınlandı", "yayında"}, "featured": {"öne çıkan?", "öne çıkan"},
	"catalog_visibility": {"katalogda görünürlük", "katalog görünürlüğü"}, "short_description": {"kısa açıklama"}, "description": {"açıklama", "tanım"},
	"date_on_sale_from": {"indirimli fiyatın başladığı tarih"}, "date_on_sale_to": {"indirimli fiyatın bittiği tarih"},
	"tax_status": {"vergi durumu"}, "tax_class": {"vergi sınıfı"}, "stock_status": {"stokta?", "stokta", "stok durumu"},
	"stock_quantity": {"stok", "stok miktarı", "stok adedi"}, "low_stock_amount": {"düşük stok miktarı"},
	"backorders": {"ön siparişe izin ver?", "yok satmaya izin ver?", "yok satmaya izin verilsin mi?"}, "sold_individually": {"ayrı ayrı mı satılıyor?", "tek tek mi satılıyor?"},
	"weight": {"ağırlık"}, "length": {"uzunluk"}, "width": {"genişlik"}, "height": {"yükseklik"},
	"reviews_allowed": {"müşteri değerlendirmelerine izin verilsin mi?", "müşteri değerlendirmelerine izin ver?"}, "purchase_note": {"satın alma notu"},
	"sale_price": {"indirimli satış fiyatı", "indirimli fiyat"}, "regular_price": {"normal fiyat", "fiyat", "satış fiyatı"}, "category_ids": {"kategoriler", "kategori"},
	"tag_ids": {"etiketler", "etiket"}, "shipping_class_id": {"gönderim sınıfı", "kargo sınıfı"}, "images": {"görseller", "görsel", "resimler"},
	"download_limit": {"indirme sınırı", "indirme limiti"}, "download_expiry": {"indirme sona erme günü", "indirme sona erme günleri"}, "parent_id": {"üst", "ebeveyn", "üst ürün"},
	"grouped_products": {"gruplanmış ürünler"}, "upsell_ids": {"yukarı satışlar"}, "cross_sell_ids": {"çapraz satışlar"}, "product_url": {"harici url", "harici bağlantı"},
	"button_text": {"düğme metni", "buton metni"}, "menu_order": {"konum", "sıra", "pozisyon"},
}

var (
	gooCSVAttrTR     = regexp.MustCompile(`^nitelik (\d+) (ismi|adı|değer\(ler\)i|değeri|görünür|genel|varsayılan)$`)
	gooCSVAttrTRKeys = map[string]string{"ismi": "name", "adı": "name", "değer(ler)i": "value", "değeri": "value", "görünür": "visible", "genel": "taxonomy", "varsayılan": "default"}
	gooCSVDownTR     = regexp.MustCompile(`^indirme (\d+) (kimliği|ismi|adı|url'si|url)$`)
	gooCSVDownTRKeys = map[string]string{"kimliği": "id", "ismi": "name", "adı": "name", "url'si": "url", "url": "url"}
	gooCSVDownIDTR   = regexp.MustCompile(`^(\d+) kimliğini indir$`)
)

// gooCSVFold is a column title for comparison: lower case (also for the Turkish İ and I), no units, one
// space between words.
func gooCSVFold(v string) string {
	v = strings.TrimPrefix(v, "\ufeff")
	v = strings.ToLower(strings.NewReplacer("İ", "i", "’", "'").Replace(v))
	v = strings.Join(strings.Fields(v), " ")
	if i := strings.Index(v, " ("); i > 0 && strings.HasSuffix(v, ")") && v != "stok kodu (sku)" {
		v = v[:i]
	}
	return v
}

// gooCSVLocalKey is the field of a title that is not WooCommerce's English one: Turkish, or in the
// site's language as Pursae translates it.
func (s *Server) gooCSVLocalKey(header string) string {
	h := gooCSVFold(header)
	hI := strings.ReplaceAll(h, "i", "ı") // "FIYAT" typed with a dotless capital I
	for _, col := range s.gooCSVColumns() {
		for _, t := range gooCSVTitlesTR[col.Key] {
			if t == h || strings.ReplaceAll(t, "i", "ı") == hI {
				return col.Key
			}
		}
	}
	if m := gooCSVAttrTR.FindStringSubmatch(h); m != nil {
		return "attributes:" + gooCSVAttrTRKeys[m[2]] + m[1]
	}
	if m := gooCSVDownTR.FindStringSubmatch(h); m != nil {
		return "downloads:" + gooCSVDownTRKeys[m[2]] + m[1]
	}
	if m := gooCSVDownIDTR.FindStringSubmatch(h); m != nil {
		return "downloads:id" + m[1]
	}
	if s.lang != nil {
		if cat := s.lang.Catalog(s.siteLocale()); cat != nil && !cat.Empty() {
			for _, col := range s.gooCSVColumns() {
				title := col.Header
				if i := strings.Index(title, " ("); i > 0 {
					title = title[:i]
				}
				if gooCSVFold(cat.T(col.Header)) == h || gooCSVFold(cat.T(title)) == h {
					return col.Key
				}
			}
		}
	}
	return ""
}

// gooCSVDelimiters are what the importer recognises by itself.
var gooCSVDelimiters = []string{",", ";", "\t", "|"}

// gooCSVDetect returns the separator of a file: the one that splits the first line into the most titles
// the importer knows, else into the most columns; "," when nothing splits it.
func (s *Server) gooCSVDetect(data []byte) string {
	best, bestKnown, bestCols := ",", 0, 1
	for _, d := range gooCSVDelimiters {
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")))
		r.FieldsPerRecord, r.LazyQuotes, r.Comma = -1, true, []rune(d)[0]
		row, err := r.Read()
		if err != nil {
			continue
		}
		known := 0
		for _, h := range row {
			if s.gooCSVHeaderKey(h) != "" {
				known++
			}
		}
		if known > bestKnown || known == bestKnown && len(row) > bestCols {
			best, bestKnown, bestCols = d, known, len(row)
		}
	}
	return best
}

// gooCSVDelimiterArg reads the Delimiter field: empty or "auto" detects it, "\t" and "tab" are a tab.
func (s *Server) gooCSVDelimiterArg(v string, data []byte) string {
	switch t := strings.ToLower(strings.TrimSpace(v)); {
	case v == "\t" || t == `\t` || t == "tab":
		return "\t"
	case t == "" || t == "auto":
		return s.gooCSVDetect(data)
	default:
		return string([]rune(strings.TrimSpace(v))[0])
	}
}

// gooCSVText returns a file as UTF-8. Excel's plain "CSV" is in the Windows character set of the country:
// on a Turkish site windows-1254, else windows-1252.
func (s *Server) gooCSVText(data []byte) ([]byte, error) {
	if utf8.Valid(data) {
		return data, nil
	}
	cm := charmap.Windows1252
	if strings.HasPrefix(s.siteLocale(), "tr") {
		cm = charmap.Windows1254
	}
	return io.ReadAll(cm.NewDecoder().Reader(strings.NewReader(string(data))))
}

// gooCSVThousands reports whether v is a whole number written with the store's thousands separator
// ("1.249" on a Turkish shop is 1249, not 1.249).
func gooCSVThousands(v, thousand string, decimals int) bool {
	if thousand != "." || decimals > 2 {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(v, "-"), ".")
	if len(parts) < 2 || len(parts[0]) == 0 || len(parts[0]) > 3 || parts[0][0] == '0' {
		return false
	}
	for i, p := range parts {
		if _, err := strconv.ParseUint(p, 10, 32); err != nil || i > 0 && len(p) != 3 {
			return false
		}
	}
	return true
}

var gooImportLogRe = regexp.MustCompile(`^Row (\d+)( \(.*?\))?: (.*)$`)

// gooImportLog is the importer's messages in the language of the user. The row and the product are kept
// out of the lookup: a product called "Failed" stays as it is.
func (s *Server) gooImportLog(c *gin.Context, list []string) []string {
	out := make([]string, len(list))
	for i, l := range list {
		out[i] = l
		if m := gooImportLogRe.FindStringSubmatch(l); m != nil {
			out[i] = i18n.Sprintf(s.__(c, "Row %s"), m[1]) + m[2] + ": " + s.__(c, m[3])
		}
	}
	return out
}
