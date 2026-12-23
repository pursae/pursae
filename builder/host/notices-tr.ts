/**
 * Turkish strings of the host's notices, prompts and errors (publish.ts, rest.ts, cms-host.ts,
 * MediaPicker.tsx), kept beside them so they add no lines to the shared host catalog
 * (./i18n-tr.ts). tn() falls back to the host's t(). test/host/notices-i18n.test.ts checks that
 * every literal tn() call has an entry with the same {placeholders}.
 */
import { lang, type Vars } from '@/builder/i18n'
import { t as hostT } from './i18n'

export const NOTICES_TR: Readonly<Record<string, string>> = {
  " at {time}": " ({time})", // i18n-ignore
  " from {time}": " ({time})", // i18n-ignore
  "1 image": "1 görsel", // i18n-ignore
  "{n} images": "{n} görsel", // i18n-ignore
  "Another user": "Başka bir kullanıcı", // i18n-ignore
  "Cancel": "Vazgeç", // i18n-ignore
  "Some buttons have no link": "Bazı düğmelerin bağlantısı yok", // i18n-ignore
  "Nothing happens when a visitor clicks these: {names}. Select a button and choose where it goes, or publish the page as it is.": "Ziyaretçi şunlara tıklayınca hiçbir şey olmaz: {names}. Düğmeyi seçip nereye gideceğini belirleyin ya da sayfayı bu haliyle yayınlayın.", // i18n-ignore
  "Go back and add links": "Dön ve bağlantı ekle", // i18n-ignore
  "Publish anyway": "Yine de yayınla", // i18n-ignore
  "The classes could not be saved: {m}": "Class'lar kaydedilemedi: {m}", // i18n-ignore
  "Close": "Kapat", // i18n-ignore
  "Changes could not be saved": "Değişiklikler kaydedilemedi", // i18n-ignore
  "Changes could not be saved. Check your connection; saving is retried.": "Değişiklikler kaydedilemedi. Bağlantınızı kontrol edin; kaydetme yeniden denenecek.", // i18n-ignore
  "Changes could not be saved: {reason}": "Değişiklikler kaydedilemedi: {reason}", // i18n-ignore
  "Discard changes": "Değişiklikleri at", // i18n-ignore
  "Discard your unpublished changes?": "Yayınlanmamış değişiklikleriniz atılsın mı?", // i18n-ignore
  "The page goes back to its published version. This cannot be undone.": "Sayfa yayındaki sürümüne döner. Bu işlem geri alınamaz.", // i18n-ignore
  "Keep my changes": "Değişikliklerimi koru", // i18n-ignore
  "Your changes could not be discarded": "Değişiklikleriniz atılamadı", // i18n-ignore
  "They are still saved as your draft. Reload the page and try again.": "Hâlâ taslağınız olarak kayıtlılar. Sayfayı yenileyip tekrar deneyin.", // i18n-ignore
  "Your unpublished changes{when} were restored.": "Yayınlanmamış değişiklikleriniz{when} geri yüklendi.", // i18n-ignore
  "Keep": "Koru", // i18n-ignore
  "Drop an image to upload it": "Yüklemek için görseli buraya bırakın", // i18n-ignore
  "Edited outside the builder": "Düzenleyici dışında değiştirildi", // i18n-ignore
  "This page was changed in another editor. If you publish from here, this version replaces those changes.": "Bu sayfa başka bir düzenleyicide değiştirilmiş. Buradan yayınlarsanız o değişikliklerin yerine bu sürüm geçer.", // i18n-ignore
  "Exit": "Çık", // i18n-ignore
  "Forms are sent from the published page.": "Formlar yayındaki sayfadan gönderilir.", // i18n-ignore
  "Images": "Görseller", // i18n-ignore
  "Leave the builder": "Düzenleyiciden çık", // i18n-ignore
  "Leaving the builder": "Düzenleyiciden çıkılıyor", // i18n-ignore
  "Load more": "Daha fazla yükle", // i18n-ignore
  "Load their version": "Onların sürümünü yükle", // i18n-ignore
  "Loading the latest version…": "En son sürüm yükleniyor…", // i18n-ignore
  "Loading…": "Yükleniyor…", // i18n-ignore
  "Media Library": "Ortam Kütüphanesi", // i18n-ignore
  "No images match “{q}”.": "“{q}” ile eşleşen görsel yok.", // i18n-ignore
  "No images yet.": "Henüz görsel yok.", // i18n-ignore
  "No images yet. Upload one or drop it here.": "Henüz görsel yok. Bir görsel yükleyin ya da buraya bırakın.", // i18n-ignore
  "Not found.": "Bulunamadı.", // i18n-ignore
  "Page published": "Sayfa yayınlandı", // i18n-ignore
  "Published privately": "Özel olarak yayınlandı", // i18n-ignore
  "Saved as draft": "Taslak olarak kaydedildi", // i18n-ignore
  "Scheduled": "Zamanlandı", // i18n-ignore
  "Submitted for review": "İncelemeye gönderildi", // i18n-ignore
  "View page": "Sayfayı görüntüle", // i18n-ignore
  "Part of this page cannot be published. Undo your last changes and try again.": "Sayfanın bir kısmı yayınlanamıyor. Son değişikliklerinizi geri alıp tekrar deneyin.", // i18n-ignore
  "The CSS ID in “{name}” cannot be saved: use letters, digits, - and _, starting with a letter. Fix it or undo your last change.": "“{name}” içindeki CSS kimliği kaydedilemiyor: harf, rakam, - ve _ kullanın, bir harfle başlayın. Düzeltin ya da son değişikliğinizi geri alın.", // i18n-ignore
  "A link or image address in “{name}” cannot be saved. Fix it or undo your last change.": "“{name}” içindeki bir bağlantı ya da görsel adresi kaydedilemiyor. Düzeltin ya da son değişikliğinizi geri alın.", // i18n-ignore
  "Something in “{name}” cannot be saved. Fix it or undo your last change.": "“{name}” içindeki bir değer kaydedilemiyor. Düzeltin ya da son değişikliğinizi geri alın.", // i18n-ignore
  "Part of this page cannot be saved. Undo your last change and try again.": "Sayfanın bir kısmı kaydedilemiyor. Son değişikliğinizi geri alıp tekrar deneyin.", // i18n-ignore
  "Publish and replace": "Yayınla ve değiştir", // i18n-ignore
  "Publish mine anyway": "Yine de benimkini yayınla", // i18n-ignore
  "Published elsewhere": "Başka yerde yayınlandı", // i18n-ignore
  "Someone else published this page after you opened it. Your changes are saved as your draft; publishing will ask before replacing their version.": "Siz açtıktan sonra bu sayfayı başka biri yayınladı. Değişiklikleriniz taslağınız olarak kaydedildi; yayınlarken onların sürümünü değiştirmeden önce size sorulur.", // i18n-ignore
  "Publishing cancelled": "Yayınlama iptal edildi", // i18n-ignore
  "Reload": "Yenile", // i18n-ignore
  "Reload required": "Yenilemeniz gerekiyor", // i18n-ignore
  "Reload the editor before publishing.": "Yayınlamadan önce düzenleyiciyi yenileyin.", // i18n-ignore
  "Retry": "Tekrar dene", // i18n-ignore
  "Search images": "Görsel ara", // i18n-ignore
  "Some content was removed for safety. Check the published page.": "Güvenlik için bazı içerikler kaldırıldı. Yayındaki sayfayı kontrol edin.", // i18n-ignore
  "For safety, this was taken out of the published page: {names}. Check the page.": "Güvenlik için yayındaki sayfadan şunlar çıkarıldı: {names}. Sayfayı kontrol edin.", // i18n-ignore
  "Some content was tidied up for safety. Check the published page.": "Güvenlik için bazı içerikler düzenlendi. Yayındaki sayfayı kontrol edin.", // i18n-ignore
  "Some styles were removed for safety. If something looks broken, ask your administrator.": "Güvenlik için bazı stiller kaldırıldı. Bir şey bozuk görünürse yöneticinize sorun.", // i18n-ignore
  "Your account can't publish custom code, so code sections were removed. An administrator can publish them for you.": "Hesabınız özel kod yayınlayamıyor; kod bölümleri kaldırıldı. Bir yönetici sizin için yayınlayabilir.", // i18n-ignore
  "Your account can't publish custom code, so your custom styles were removed. An administrator can publish them for you.": "Hesabınız özel kod yayınlayamıyor; özel stilleriniz kaldırıldı. Bir yönetici sizin için yayınlayabilir.", // i18n-ignore
  "Someone else is editing": "Başka biri düzenliyor", // i18n-ignore
  "{name} is editing this page right now. Take over to publish your version.": "{name} şu anda bu sayfayı düzenliyor. Kendi sürümünüzü yayınlamak için devralın.", // i18n-ignore
  "{name} is editing this page. Your changes are saved as your own draft; take over to publish them.": "{name} bu sayfayı düzenliyor. Değişiklikleriniz kendi taslağınız olarak kaydediliyor; yayınlamak için devralın.", // i18n-ignore
  "{name} published this page{when} after you started editing. Publishing now replaces their version.": "Siz düzenlemeye başladıktan sonra {name} bu sayfayı yayınladı{when}. Şimdi yayınlarsanız onların sürümünün yerine sizinki geçer.", // i18n-ignore
  "Take over": "Devral", // i18n-ignore
  "Take over and publish": "Devral ve yayınla", // i18n-ignore
  "This page was published by someone else": "Bu sayfayı başka biri yayınladı", // i18n-ignore
  "Something went wrong ({status}). Try again in a moment.": "Bir sorun oldu ({status}). Birazdan tekrar deneyin.", // i18n-ignore
  "Something went wrong. Try again in a moment.": "Bir sorun oldu. Birazdan tekrar deneyin.", // i18n-ignore
  "Something went wrong. Your work is safe; try again in a moment.": "Bir sorun oldu. Çalışmanız güvende; birazdan tekrar deneyin.", // i18n-ignore
  "The editor is out of date. Reload it to publish.": "Düzenleyici güncel değil. Yayınlamak için yenileyin.", // i18n-ignore
  "This editor is out of date. Reload it to publish; your changes are kept as a draft.": "Bu düzenleyici güncel değil. Yayınlamak için yenileyin; değişiklikleriniz taslak olarak saklanıyor.", // i18n-ignore
  "The editor was updated. Reload to keep working; your last saved draft is kept.": "Düzenleyici güncellendi. Çalışmaya devam etmek için yenileyin; son kaydedilen taslağınız saklanıyor.", // i18n-ignore
  "The editor was updated. Reload to publish.": "Düzenleyici güncellendi. Yayınlamak için yenileyin.", // i18n-ignore
  "The media library could not be loaded.": "Ortam kütüphanesi yüklenemedi.", // i18n-ignore
  "The page contains content that cannot be saved.": "Sayfada kaydedilemeyen içerik var.", // i18n-ignore
  "The page could not be prepared for publishing. Reload the page and try again.": "Sayfa yayına hazırlanamadı. Sayfayı yenileyip tekrar deneyin.", // i18n-ignore
  "The page could not be published. Try again.": "Sayfa yayınlanamadı. Tekrar deneyin.", // i18n-ignore
  "The page was changed by someone else.": "Sayfa başka biri tarafından değiştirildi.", // i18n-ignore
  "The server could not be reached. Check your connection.": "Bağlantı kurulamadı. İnternet bağlantınızı kontrol edin.", // i18n-ignore
  "The upload did not finish. Try again.": "Yükleme tamamlanmadı. Tekrar deneyin.", // i18n-ignore
  "This page is too large to publish (limit {mb} MB). Remove large images or some sections and try again.": "Bu sayfa yayınlanamayacak kadar büyük (sınır {mb} MB). Büyük görselleri ya da bazı bölümleri kaldırıp tekrar deneyin.", // i18n-ignore
  "This page is too large to publish. Remove large images or some sections and try again.": "Bu sayfa yayınlanamayacak kadar büyük. Büyük görselleri ya da bazı bölümleri kaldırıp tekrar deneyin.", // i18n-ignore
  "The page could not be prepared for publishing right now. Wait a few seconds and try again; your changes are kept as a draft.": "Sayfa şu an yayına hazırlanamadı. Birkaç saniye bekleyip tekrar deneyin; değişiklikleriniz taslak olarak duruyor.", // i18n-ignore
  "This page is too large to save. Remove large images or some sections and try again.": "Bu sayfa kaydedilemeyecek kadar büyük. Büyük görselleri ya da bazı bölümleri kaldırıp tekrar deneyin.", // i18n-ignore
  "This page no longer exists, so your changes cannot be saved. Copy anything you need, then reload.": "Bu sayfa artık yok, bu yüzden değişiklikleriniz kaydedilemiyor. Gerekenleri kopyalayıp sayfayı yenileyin.", // i18n-ignore
  "Too many requests. Wait a moment and try again.": "Çok fazla istek gönderildi. Biraz bekleyip tekrar deneyin.", // i18n-ignore
  "Upload": "Yükle", // i18n-ignore
  "Uploading…": "Yükleniyor…", // i18n-ignore
  "Use image": "Görseli kullan", // i18n-ignore
  "You are not allowed to do that, or your session has ended.": "Bunu yapma izniniz yok ya da oturumunuz kapandı.", // i18n-ignore
  "You are not allowed to upload files.": "Dosya yükleme izniniz yok.", // i18n-ignore
  "Your session has ended. Log in again in another tab; your changes stay here.": "Oturumunuz kapandı. Başka bir sekmede yeniden giriş yapın; değişiklikleriniz burada duruyor.", // i18n-ignore
  "{file} could not be uploaded.": "{file} yüklenemedi.", // i18n-ignore
  "{file} is larger than the upload limit ({size}).": "{file} yükleme sınırından ({size}) büyük.", // i18n-ignore
  "{file} is not an image. Choose a JPG, PNG, GIF, WebP or SVG file.": "{file} bir görsel değil. JPG, PNG, GIF, WebP ya da SVG dosyası seçin.", // i18n-ignore
  "{file} is not a font. Choose a .woff2 or .woff file.": "{file} bir yazı tipi değil. .woff2 ya da .woff dosyası seçin.", // i18n-ignore
  "{file}: this file type is not allowed.": "{file}: bu dosya türüne izin verilmiyor.", // i18n-ignore
  "{file}: {reason}": "{file}: {reason}", // i18n-ignore
}

/** A host notice string `source` (English) in the editor's language, with {placeholders} filled. */
export function tn(source: string, vars?: Vars): string {
  if (lang() === 'tr' && NOTICES_TR[source]) {
    const msg = NOTICES_TR[source]
    return vars ? msg.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k] ?? '') : m)) : msg
  }
  return hostT(source, vars)
}
