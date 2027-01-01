# Etiket değişkenleri

[English](labels.md)

Değişken, süslü parantez içindeki bir sözcüktür, örneğin `{model}`. Bir metne, QR koda ya da barkoda yazarsınız; program
yazdırırken yerine diskin değerini koyar. Etiketi bir kez tasarlar, bütün disklerde kullanırsınız.

![Etiket tasarımcısı](guide/labels.png)

- [Değişken kullanma](#değişken-kullanma)
- [Bütün değişkenler](#bütün-değişkenler)
- [Örnekler](#örnekler)
- [Bilmekte fayda var](#bilmekte-fayda-var)

## Değişken kullanma

1. **Etiketler** sayfasını açın ve bir şablon seçin.
2. Etiketteki bir metne tıklayın ya da **Metin**, **QR kod** veya **Barkod** ekleyin.
3. Sağda, **İçerik** bölümündeki **Alan ekle** listesinden seçin ya da değişkeni elle yazın.
4. Gerçek değerleri görmek için etiketin altındaki **Önizleme** kısmından bir disk seçin.

Değişkenleri kendi yazınızla karıştırabilirsiniz: `S/N {serial}` yazarsanız `S/N S6PTNM0T512345K` basılır.

## Bütün değişkenler

| Değişken | Ne yazar | Örnek |
| --- | --- | --- |
| `{model}` | Diskin bildirdiği model adı | Samsung SSD 870 EVO 1TB |
| `{serial}` | Seri numarası. Diski sonradan bulmak için kullanın | S6PTNM0T512345K |
| `{capacity}` | Diskin kapasitesi | 1 TB |
| `{type}` | HDD, SSD ya da NVMe | SSD |
| `{connection}` | Diskin o anda nasıl bağlı olduğu | USB |
| `{firmware}` | Diskin yazılım sürümü | SVT02B6Q |
| `{health}` | Sağlık yüzdesi. Disk bilgi vermiyorsa `?` | %96 |
| `{status}` | Sonuç, yazıyla: Sağlam, Yıpranmış, Değiştirin ya da Bilinmiyor | Sağlam |
| `{hours}` | Diskin toplam kaç saat açık kaldığı | 11.820 saat |
| `{days}` | Aynı süre, daha kolay okunur haliyle | 492 gün |
| `{cycles}` | Diskin kaç kez açıldığı | 402 |
| `{written}` | Diske bugüne kadar yazılan toplam veri. SSD'nin aşınmasını gösterir | 41 TB |
| `{bad_sectors}` | Diskteki bozuk alan sayısı. 0 olmalı | 0 |
| `{temperature}` | Son okumadaki sıcaklık | 34°C |
| `{date}` | Yazdırma tarihi | 1.01.2027 |
| `{time}` | Yazdırma saati | 17:44 |
| `{company}` | **Ayarlar** sayfasındaki firma adı | Örnek Ltd. |
| `{note}` | Yazdırma penceresinde girdiğiniz not, her baskıda farklı olabilir | Müşteri 1042 |

Resimler için bir tane daha var: `{logo}` resmi, **Ayarlar** sayfasındaki logodur. Orada değiştirince bütün etiketler
yeni logoyu kullanır.

## Örnekler

**Diskle ilgili her şeyi içeren QR kod.** Telefon kodu okuyunca şu yazı çıkar:

```text
{model}
S/N {serial}
{capacity}
{health} {status}
{date}
```

**Kendi envanterinizdeki sayfayı açan QR kod.** Adresi kendinizinkiyle değiştirin:

```text
https://envanter.example.com/disk/{serial}
```

**El tipi okuyucu için barkod:** `{serial}`

**Raf etiketi:** `{capacity} {type}, {health}` yazarsanız `1 TB SSD, %96` basılır

**Kim, ne zaman test etti:** `{company} tarafından {date} günü test edildi`

## Bilmekte fayda var

- Değişkenleri küçük harfle ve boşluksuz yazın. `{modell}` gibi bilinmeyen bir sözcük etikette olduğu gibi kalır;
  hatayı hemen görürsünüz.
- Diskin bildirmediği bir değer `–` olarak basılır.
- Sayılar, tarihler ve sonuçlar programın diline uyar. İngilizcede `{health}` `96%`, `{status}` `Healthy` yazar.
- Barkod (Code 128) yalnızca Türkçe karakter içermeyen harf, rakam ve işaret alır. En uygunu `{serial}`. `{status}` ya da
  `{temperature}` gibi değerler için QR kod kullanın.
- Uzun yazı, kutusuna sığana kadar küçülür. Okunmayacak kadar küçülürse kutuyu büyütün.
- **Dışa aktar** etiketi değişkenleriyle birlikte dosyaya kaydeder. Başkaları **İçe aktar** ile açabilir.
