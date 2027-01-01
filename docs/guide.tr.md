# Kullanım kılavuzu

[English](guide.md)

Programın her sayfasındaki **?** düğmesi bu kılavuzun kısa halini açar.

- [Başlangıç](#başlangıç)
- [Disk kontrolü](#disk-kontrolü)
- [Disk listede yoksa](#disk-listede-yoksa)
- [Silme ve biçimlendirme](#silme-ve-biçimlendirme)
- [Sistem kurma](#sistem-kurma)
- [Temizlik (debloat) seviyeleri](#temizlik-debloat-seviyeleri)
- [Temiz Windows ISO'su oluşturma](#temiz-windows-isosu-oluşturma)
- [Ventoy ile USB diskten kurma](#ventoy-ile-usb-diskten-kurma)
- [Etiket tasarlama ve yazdırma](#etiket-tasarlama-ve-yazdırma)
- [Yazıcı bağlama](#yazıcı-bağlama)
- [Ayarlar](#ayarlar)

## Başlangıç

`Demu.exe` dosyasını açın ve yönetici iznini verin. Kurulum gerekmez. Solda **Diskler**, **Sistemler** ve
**Etiketler** sayfaları, altlarında yazıcı ve ayarlar bulunur.

![Diskler sayfası](guide/disks.png)

## Disk kontrolü

1. Diski bağlayın. Birkaç saniye içinde kendiliğinden listeye gelir.
2. Listede diske tıklayın. Büyük sayı diskin sağlığıdır.

| Sonuç | Anlamı |
| --- | --- |
| Sağlam | Sorun bulunmadı |
| Yıpranmış | Çalışıyor ama aşınma veya hata var. Önemli veri koymayın |
| Değiştirin | Bozuluyor olabilir. Kullanmayın |
| Sağlık okunamıyor | Disk ya da kutusu bilgi vermiyor. Bozuk olduğu anlamına gelmez |

En alttaki teknik ayrıntılar, diskin bildirdiği bütün değerleri gösterir.

## Disk listede yoksa

Listenin altındaki **Disk listede yok mu?** bağlantısına tıklayın. Açılan pencere Windows'un gördüğü USB depolama
aygıtlarını canlı gösterir. Pencere açıkken aygıtı kapatıp açın:

| Ne oluyor | Anlamı |
| --- | --- |
| Hiçbir şey değişmiyor | Bilgisayara sinyal gelmiyor: güç adaptörü, kablo, giriş ya da aygıtın kendisi |
| "Yanıt vermiyor" | Takılı ama başlayamıyor: başka kablo, başka giriş ve kendi güç adaptörünü deneyin |
| Bağlı ama disk listede yok | Aygıt çalışıyor, diski görmüyor. Diski tam oturtun ya da öbür yuvayı deneyin |

Disk kopyalama (klonlama) aygıtlarının çoğunda bilgisayarsız kopyalama modu vardır. O moddayken Windows onları görmez;
PC moduna alın.

![Windows'un USB'de gördükleri](guide/usb.png)

## Silme ve biçimlendirme

Diski seçip yapmak istediğiniz işi seçin:

| Düğme | Ne yapar | Süre |
| --- | --- | --- |
| Tüm bölümleri sil | Bölümleri kaldırır. Özel programlar veriyi hâlâ kurtarabilir | Saniyeler |
| Tamamen sıfırla | Her yere sıfır yazar ve sonucu denetler | Büyük disklerde saatler |
| Windows için biçimlendir | Tek parça boş NTFS veya exFAT sürücü yapar | Saniyeler |

Bir şey silinmeden önce seri numarasının son karakterlerini yazarsınız. Diskin üzerindeki etiketle karşılaştırın.
Windows'un çalıştığı disk her zaman kilitlidir.

## Sistem kurma

1. **Sistemler** sayfasından bir sistem indirin ya da kendi ISO dosyanızı ekleyin. Aramayla, türe göre (Windows, Windows
   Server, Linux, Sanallaştırma) ya da **Normal** ve **Debloat** seçimiyle hemen bulursunuz.
2. Diski seçin, sistem kurmayı ve ardından ISO'yu seçin.
3. Bilgisayar adı, kullanıcı ve şifre girin. Uzak Masaüstü (RDP) ya da SSH zaten açıktır.
4. [Nelerin kaldırılacağını](#temizlik-debloat-seviyeleri) seçin.
5. Seri numarasıyla onaylayın ve bekleyin. Pencere her adımı, hızı ve kalan süreyi gösterir.
6. [Diski çıkarın](#diski-çıkarma), bilgisayara takıp açın.

![Arama ve kategorilerle Sistemler sayfası](guide/systems.png)

![Sistem kurma](guide/install.png)

## Diski çıkarma

İş bitince karttaki ya da diskin adının yanındaki **Güvenle çıkar** düğmesine tıklayın. Program söyleyince diski çekin.
Dock'ta birden fazla disk varsa program önce hepsinin adını gösterir, çünkü birlikte kapanırlar.

İş sürerken bilgisayarın başından kalkacaksanız kartındaki **Her şey bitince bilgisayarı kapat** kutusunu işaretleyin.
Program kapatmadan önce bir dakika geri sayar, isterseniz durdurabilirsiniz. Bir iş başarısız olduysa bilgisayar açık
kalır, böylece ne olduğunu okuyabilirsiniz.

## Temizlik (debloat) seviyeleri

Her seviye kendinden öncekileri de içerir. Seçimin yanındaki bilgi düğmesi sisteminiz için tam listeyi açar. Bütün
sistemlerin listeleri [cleanup.md](cleanup.md) dosyasındadır.

| Seviye | Windows 10, 11 | Windows Server | Linux |
| --- | --- | --- | --- |
| Orijinal | Hiçbir şey kaldırılmaz | Hiçbir şey | Hiçbir şey |
| Basit | Reklamlar, oyunlar, haberler, Copilot, deneme uygulamaları | Öneriler | Üreticiye giden raporlar, reklamlar |
| Standart | OneDrive ve az kullanılan uygulamalar | Azure Arc, OneDrive | Snap, Bluetooth, modem, yazdırma, web yönetimi |
| Agresif | Mağaza, Edge ve temel araçlar dışında her şey | Eski parçalar, kullanım verileri | Sunucuda nadiren gereken hizmetler |
| Max | İşletim sistemi dışında her şey | Edge ve bütün ek uygulamalar | Kılavuz sayfaları, Wi-Fi araçları ve bütün ekler |

Güncellemeler, güvenlik, ağ ve uzaktan erişim her seviyede çalışır. Proxmox'ta iki seviye vardır: *Basit*, güncellemeleri
aboneliksiz çalıştırır. *Standart* ayrıca yalnızca kümelerin (cluster) ihtiyaç duyduğu yüksek erişilebilirlik hizmetlerini kapatır.

![Bir seviyenin kaldırdıkları](guide/levels.png)

## Temiz Windows ISO'su oluşturma

1. **Sistemler** sayfasında bir Windows ISO'sunun yanındaki **Temiz ISO oluştur** düğmesine tıklayın.
2. Sürümü ve bir ya da daha fazla seviyeyi seçin. İndirme klasöründe her seviye için ayrı bir ISO oluşur.
3. Windows kurulumu dosyayı örneğin *Windows 11 Pro 24H2 - Demu Debloat Max* adıyla gösterir. Diski, kullanıcıyı ve şifreyi sorar. Kendiliğinden disk silmez.

Microsoft, değiştirilmiş Windows dosyalarının dağıtılmasına izin vermez. Bu dosyaları kendi bilgisayarlarınız için kullanın.

## Ventoy ile USB diskten kurma

[Ventoy](https://www.ventoy.net), üzerine kopyaladığınız her ISO'dan bilgisayar başlatabilen bir disk hazırlar.

1. Ventoy'u diske kurun. Bu normalde diski siler.
2. ISO dosyalarını diske kopyalayın, örneğin `OlfeISO` klasörünün `Normal` ve `Debloat`
   alt klasörlerine. Program bu klasörlerdeki dosyaları da bulur.
3. Bilgisayarı bu diskten başlatın ve menüden dosyayı seçin.

Secure Boot açıksa Ventoy ilk açılışta mavi bir pencere gösterir. Oradaki adımlarla anahtarı ekleyin ya da Secure
Boot'u kapatın.

## Etiket tasarlama ve yazdırma

1. **Etiketler** sayfasını açın, soldan bir şablon ya da boş bir etiket seçin.
2. Üstten etiket boyutunu ayarlayın.
3. Metin, QR kod, barkod, çizgi ve resim ekleyin. Fareyle sürükleyin; boyut, yazı tipi ve konum sağdadır.
4. Model, seri numarası, kapasite ya da sağlık gibi alanlar ekleyin. Yazdırırken diskin değerleriyle dolarlar. [Bütün değişkenler ve örnekler](labels.tr.md)
5. Gerçek veriyle görmek için etiketin altından bir disk seçin, sonra **Yazdır** düğmesine tıklayın.

![Etiket tasarımcısı](guide/labels.png)

**Diskler** sayfasındaki **Etiket yazdır** düğmesi, seçili disk için doğrudan etiket yazdırır.

## Yazıcı bağlama

1. Yazıcıyı açın, yazıcı sayfasına girin ve yazıcıları aratın.
2. Bağlanın. En hızlı ve güvenilir yol USB kablosudur.
3. Yazıcıdaki etiketin boyutunu seçin ve bir deneme etiketi yazdırın.

Bluetooth kullanırken yazıcı aynı anda telefona bağlı olmamalıdır. Bulunmazsa kapatıp açın ve yeniden aratın. Program
NIIMBOT yazıcıları, Windows'ta kurulu bütün yazıcıları ve ZPL ya da TSPL anlayan ağ etiket yazıcılarını destekler.

## Ayarlar

Dil (32 dil), açık ya da koyu görünüm ve indirmelerin alınacağı mirror sunucusu.
