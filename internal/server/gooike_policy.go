package server

import (
	"context"
	"fmt"
	"html"
	"strings"

	"wpgo/internal/store"
)

// gooikePolicyDoc is a generated legal page: a title, a slug and block content.
type gooikePolicyDoc struct {
	Title, Slug, Content string
}

func gooikePara(s string) string {
	return "<!-- wp:paragraph -->\n<p>" + s + "</p>\n<!-- /wp:paragraph -->\n\n"
}
func gooikeHead(s string) string {
	return "<!-- wp:heading -->\n<h2>" + html.EscapeString(s) + "</h2>\n<!-- /wp:heading -->\n\n"
}
func gooikeList(items ...string) string {
	var b strings.Builder
	b.WriteString("<!-- wp:list -->\n<ul>")
	for _, i := range items {
		b.WriteString("<li>" + i + "</li>")
	}
	b.WriteString("</ul>\n<!-- /wp:list -->\n\n")
	return b.String()
}

// gooikeCookiePolicyDoc builds the cookie policy for a regulation: a template text plus the live
// [gooike_cookie_table] and [gooike_preferences] shortcodes. The owner reviews it before publishing.
func gooikeCookiePolicyDoc(reg, siteName string) gooikePolicyDoc {
	site := html.EscapeString(siteName)
	if site == "" {
		site = "this website"
		if reg == "kvkk" {
			site = "Bu"
		}
	}
	var b strings.Builder
	d := gooikePolicyDoc{Title: "Cookie Policy", Slug: "cookie-policy"}
	switch reg {
	case "kvkk":
		d = gooikePolicyDoc{Title: "Çerez Politikası", Slug: "cerez-politikasi"}
		b.WriteString(gooikePara(site + " internet sitesi, 6698 sayılı Kişisel Verilerin Korunması Kanunu (KVKK) kapsamında çerezler kullanır. Bu politika, hangi çerezlerin neden kullanıldığını ve tercihlerinizi nasıl yönetebileceğinizi açıklar."))
		b.WriteString(gooikeHead("Çerez nedir?"))
		b.WriteString(gooikePara("Çerezler, bir internet sitesini ziyaret ettiğinizde cihazınızda saklanan küçük metin dosyalarıdır. Sitenin çalışmasını sağlar, tercihlerinizi hatırlar ve sitenin nasıl kullanıldığını anlamamıza yardımcı olur."))
		b.WriteString(gooikeHead("Kullandığımız çerez türleri"))
		b.WriteString(gooikeList("<strong>Zorunlu çerezler:</strong> Sitenin çalışması için gereklidir ve açık rıza gerektirmez.", "<strong>Tercih çerezleri:</strong> Dil gibi seçimlerinizi hatırlar.", "<strong>İstatistik çerezleri:</strong> Ziyaretlerin anonim olarak ölçülmesini sağlar.", "<strong>Pazarlama çerezleri:</strong> İlginizi çeken içerik ve reklamları göstermek için kullanılır."))
		b.WriteString(gooikeHead("Kullanılan çerezler"))
		b.WriteString("[gooike_cookie_table]\n\n")
		b.WriteString(gooikeHead("Tercihlerinizi yönetin"))
		b.WriteString(gooikePara("Zorunlu olmayan çerezler yalnızca açık rıza verdiğinizde çalışır. Rızanızı dilediğiniz zaman geri çekebilirsiniz: [gooike_preferences text=\"Çerez tercihlerini değiştir\"]"))
		b.WriteString(gooikePara("Kişisel verilerinizin işlenmesine ilişkin ayrıntılı bilgi için Aydınlatma Metni'ni inceleyiniz."))
	case "ccpa":
		b.WriteString(gooikePara(site + " uses cookies and similar technologies. This policy explains what they are, why we use them and how you can opt out of the sale or sharing of your personal information under the CCPA/CPRA."))
		b.WriteString(gooikeHead("What are cookies?"))
		b.WriteString(gooikePara("Cookies are small text files stored on your device when you visit a website. They keep the site working, remember your choices and help us understand how the site is used."))
		b.WriteString(gooikeHead("Cookies we use"))
		b.WriteString("[gooike_cookie_table]\n\n")
		b.WriteString(gooikeHead("Your choices"))
		b.WriteString(gooikePara("You can opt out of the sale or sharing of your personal information at any time: [gooike_preferences text=\"Do Not Sell or Share My Personal Information\"]. We also honor the Global Privacy Control signal sent by your browser."))
	default:
		b.WriteString(gooikePara(site + " uses cookies and similar technologies. This policy explains what they are, why we use them and how you can control them, in line with the GDPR and the ePrivacy rules."))
		b.WriteString(gooikeHead("What are cookies?"))
		b.WriteString(gooikePara("Cookies are small text files stored on your device when you visit a website. They keep the site working, remember your choices and help us understand how the site is used."))
		b.WriteString(gooikeHead("Types of cookies we use"))
		b.WriteString(gooikeList("<strong>Necessary:</strong> required for the site to work; they do not need consent.", "<strong>Preferences:</strong> remember choices such as your language.", "<strong>Statistics:</strong> measure how visitors use the site.", "<strong>Marketing:</strong> show relevant content and advertising."))
		b.WriteString(gooikeHead("Cookies in detail"))
		b.WriteString("[gooike_cookie_table]\n\n")
		b.WriteString(gooikeHead("Manage your consent"))
		b.WriteString(gooikePara("Optional cookies are only set after you agree. You can change or withdraw your consent at any time: [gooike_preferences text=\"Change cookie settings\"]"))
	}
	d.Content = b.String()
	return d
}

// gooikeNoticeDoc is the Turkish KVKK information notice (Aydınlatma Metni) template.
func gooikeNoticeDoc(siteName string) gooikePolicyDoc {
	site := html.EscapeString(siteName)
	if site == "" {
		site = "[Veri sorumlusunun unvanı]"
	}
	var b strings.Builder
	b.WriteString(gooikePara("Bu Aydınlatma Metni, 6698 sayılı Kişisel Verilerin Korunması Kanunu'nun 10. maddesi uyarınca veri sorumlusu sıfatıyla <strong>" + site + "</strong> tarafından hazırlanmıştır. Aşağıdaki boş alanları yayınlamadan önce doldurunuz."))
	b.WriteString(gooikeHead("1. Veri sorumlusu"))
	b.WriteString(gooikePara("Unvan: " + site + " &mdash; Adres: [adres] &mdash; E-posta: [e-posta]"))
	b.WriteString(gooikeHead("2. İşlenen kişisel veriler ve amaçlar"))
	b.WriteString(gooikePara("İnternet sitemizi ziyaret ettiğinizde IP adresiniz, cihaz ve tarayıcı bilgileriniz ile çerezler aracılığıyla elde edilen kullanım verileriniz işlenir. Bu veriler sitenin çalışmasını sağlamak, güvenliği korumak, istatistik çıkarmak ve açık rızanız varsa pazarlama faaliyetleri yürütmek amaçlarıyla işlenir."))
	b.WriteString(gooikeHead("3. Hukuki sebepler"))
	b.WriteString(gooikePara("Veriler, KVKK madde 5/2 kapsamında sözleşmenin kurulması veya ifası, hukuki yükümlülüğün yerine getirilmesi ve meşru menfaat sebeplerine; zorunlu olmayan çerezler bakımından açık rızanıza dayanılarak işlenir."))
	b.WriteString(gooikeHead("4. Verilerin aktarılması"))
	b.WriteString(gooikePara("Verileriniz, yukarıdaki amaçlarla sınırlı olmak üzere hizmet sağlayıcılarımıza ve kanunen yetkili kamu kurumlarına aktarılabilir. Yurt dışına aktarım yapılıyorsa KVKK madde 9'a uygun olarak gerçekleştirilir."))
	b.WriteString(gooikeHead("5. Çerezler"))
	b.WriteString(gooikePara("Çerezlerin türleri ve tercihlerinizi yönetme yolları Çerez Politikası'nda açıklanmıştır. Tercihlerinizi buradan değiştirebilirsiniz: [gooike_preferences text=\"Çerez tercihlerini değiştir\"]"))
	b.WriteString(gooikeHead("6. Haklarınız"))
	b.WriteString(gooikePara("KVKK madde 11 uyarınca aşağıdaki haklara sahipsiniz:"))
	b.WriteString(gooikeList("Kişisel verilerinizin işlenip işlenmediğini öğrenme", "İşlenmişse buna ilişkin bilgi talep etme", "İşlenme amacını ve amacına uygun kullanılıp kullanılmadığını öğrenme", "Yurt içinde veya yurt dışında aktarıldığı üçüncü kişileri bilme", "Eksik veya yanlış işlenmişse düzeltilmesini isteme", "KVKK madde 7 kapsamında silinmesini veya yok edilmesini isteme", "Düzeltme, silme ve yok etme işlemlerinin aktarıldığı üçüncü kişilere bildirilmesini isteme", "İşlenen verilerin analiz edilmesi sonucu aleyhinize bir sonuç ortaya çıkmasına itiraz etme", "Kanuna aykırı işleme nedeniyle zarara uğramanız halinde zararın giderilmesini talep etme"))
	b.WriteString(gooikePara("Başvurularınızı yukarıdaki e-posta adresine veya yazılı olarak iletebilirsiniz."))
	return gooikePolicyDoc{Title: "Aydınlatma Metni", Slug: "aydinlatma-metni", Content: b.String()}
}

// gooikeCreatePolicyPages inserts the documents for a regulation as draft pages (the owner reviews
// the text before publishing) and returns their titles and edit links.
func (s *Server) gooikeCreatePolicyPages(ctx context.Context, reg string, authorID int64) ([]string, error) {
	site := s.settings.String("blogname")
	docs := []gooikePolicyDoc{gooikeCookiePolicyDoc(reg, site)}
	if reg == "kvkk" {
		docs = append(docs, gooikeNoticeDoc(site))
	}
	var made []string
	for _, d := range docs {
		slug, err := s.store.UniqueSlug(ctx, "page", 0, d.Slug, 0)
		if err != nil {
			return made, err
		}
		p := &store.Post{Type: "page", Title: d.Title, Slug: slug, Status: "draft", AuthorID: authorID, Content: d.Content}
		if err := s.store.InsertPost(ctx, p); err != nil {
			return made, err
		}
		made = append(made, fmt.Sprintf("%s (#%d)", d.Title, p.ID))
	}
	return made, nil
}
