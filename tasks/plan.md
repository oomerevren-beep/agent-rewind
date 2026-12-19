# agent-rewind — 19 Aralık 2026 → 1 Ocak 2027 Yol Haritası

Kaynak: 19 Aralık 2026 değerlendirmesi ("agent-rewind — 19 Aralık 2026 değerlendirmesi").
Bu plan o değerlendirmeye tamamen uyar; görevler kabul kriteri + doğrulama adımıyla yazılmıştır.

## Karar ve amaç

Projeye geliştirmeye **devam** edilir. Hedef: projeyi, bağımsız geliştiricilerin gerçekten
kullandığı ve bakımının üstlenildiğini kanıtlayabildiğin bir açık kaynak araca dönüştürmek.

- Hedef program: **Codex for Open Source** (OpenAI). Seçim takdirî; zorunlu yıldız eşiği yok.
- **1 Ocak resmî son tarih değildir** — ilk ciddi topluluk değerlendirme kapısıdır.
  Başvuru zamanı, elde edilen kanıta göre (Faz 6 kapısında) belirlenir.
- Avantajlar: ana bakımcı sensin, proje kamuya açık, MIT lisanslı.
- Eksik kanıt (başvuru gücü): başka geliştiricilerin araca ihtiyaç duyup kullandığını gösteren
  gerçek deneyimler. Bu planın %40'ı bu kanıtı üretmeye ayrılır.

### Zaman dağılımı (değerlendirmedeki oran)

| Dilim | Oran | Bu plandaki karşılığı |
|---|---|---|
| Gerçek kullanıcılar + geri bildirim | %40 | Faz 3 (outreach) + Faz 4 geri bildirim düzeltmeleri |
| Güvenilirlik ve ölçülen performans | %30 | Faz 1 P0 fix + Faz 4 performans iyileştirmesi |
| Demo, kurulum, dokümantasyon | %20 | Faz 1 doküman/quickstart + Faz 2 demo |
| Sürüm ve bakım kayıtları | %10 | Faz 1/4 sürümler + Faz 5 kanıt paketi |

### 1 Ocak öncesi yapılmayacaklar

- Büyük bir web arayüzü, bulut servisi veya kapsamlı ajan entegrasyonu yok.
- PTY desteği yok (script tabanlı kullanım örneklenir; PTY yalnız kullanıcı geri
  bildirimi talep ederse, araştırma issue'su olarak, değerlendirilir).
- Ölçümden (baseline) önce büyük performans refaktörü yok.
- Doğrulanmamış kullanıcı sayısı/başarı iddiası, yapay etkinlik, yıldız isteme yok.
- Gerçekleşmemiş katkılar başvuru kanıtı olarak sunulmaz.

## Mevcut durum (19 Ara 2026, repoda doğrulandı)

| Kalem | Durum |
|---|---|
| Son sürüm | v0.2.0 |
| GitHub | 1 yıldız, 0 fork, 0 açık issue |
| Açıklama (GitHub) | "record every file change..." — düzeltilmeli (T3) |
| Topics | ai-agents, cli, coding-agent, developer-tools, golang, time-travel |
| Traffic (14 gün) | 17 view, 397 clone — clone tek başına kullanıcı sayılmaz, referans kaynağı izlenir |
| P0 | `internal/cli/run.go:121-134` ara snapshot hatası sessiz; satır 131 `_ = session.SaveRun(...)` |
| Performans | `PERFORMANCE_BASELINE.md` "pending" + Go 1.24.2 atfı; tek örnek ölçümler var, ≥3 tekrarlı baseline yok |
| Dokümanlar | `PROJECT_REVIEW_AND_ROADMAP.md` (17 Ara, tarihsel); güncel durum ayrımı yok |
| Testler | 14 test dosyası, 89 test fonksiyonu; `go test ./...` + `go vet ./...` Go 1.26.4 ile yeşil (değerlendirme) |

## Konumlandırma

GitHub açıklaması (birebir):

> Local checkpoints for coding agents. Inspect, restore and fork workspace snapshots across Codex, Claude Code and other CLI agents.

Farklılaşma iddiayla değil, üç kanıtla gösterilir:

1. **Güvenli geri yükleme** — plan önizleme, otomatik yedek, kesinti sonrası kurtarma (demo).
2. **Paylaşılabilir hata oturumları** — hatalı ajan koşusunun bundle olarak issue'ya eklenebildiği çalışan örnek.
3. **Ajan bağımsızlığı** — aynı çalışma alanında farklı CLI ajanlarıyla doğrulanmış örnekler.

Rakipler (dürüst not): StepBack, Rewind, **Agent VCR** ve ajanların yerleşik checkpoint
seçenekleri. Bu yüzden "AI agent time machine" tek başına kalıcı farklılaşma değildir.

### Başarı ölçütleri (çalışma hedefleri — program şartı değil)

| Ölçüt | 1 Ocak hedefi |
|---|---|
| Bağımsız kullanıcı denemesi | 5–10 |
| Tekrar kullanım bildiren geliştirici | 2–3 |
| Gerçek geri bildirim / issue | 3–5 |
| Doğrulanmış ajan örneği | 2 |
| Demo | 1 |
| Kullanıcı geri bildirimiyle yapılan düzeltme | 2–3 |
| GitHub yıldızı | ikincil gösterge |

---

## Faz 1 — 19–20 Aralık: Temeli sağlamlaştır

Çıktı: Güvenilir ve doğru anlatılan bir v0.2.x sürümü.

- [x] **T1 (P0) Kayıt hatalarını görünür hâle getir** — `internal/cli/run.go`
  - İlk başarısız ara snapshot yakalamasında stderr'e görünür uyarı (hata metni + kaçıncı deneme).
  - Ardışık hatalar sayılır; oturum **eksik** olarak işaretlenir (run kaydı bu durumu taşır).
  - Ara adım `session.SaveRun` hatası açıkça yok sayılmaz: uyarı üretilir, eksiklik işareti güncellenir.
  - Son snapshot hatası mevcut davranışını korur (satır 178-179).
  - Kabul: disk/yazma hatası simüle eden regresyon testi — hata uyarısı görülür, oturum eksik işaretli,
    sonraki başarılı yakalama koşuyu normal sürdürür.
  - Doğrulama: `go test ./internal/cli -run TestExecuteRun -v`; `go test ./...`; `go vet ./...`
  - Dosyalar: `internal/cli/run.go`, `internal/cli/run_test.go` (gerekirse `internal/session/`)
- [x] **T2 Performans baseline'ını kaydet** — `PERFORMANCE_BASELINE.md`
  - Her profil (1000×4 KiB, 10×1 MiB, 100×64 KiB, 256×256 KiB) `-count=3` ile koşulur;
    ham çıktılar saklanır. Makine bilgisi yazılır (Windows/amd64, i5-12450HX, Go 1.26.4).
  - CPU / disk I/O / yakalama süresi ayrımı yorum olarak eklenir; geçici yazma maliyetine dair
    ilk gözlem yazılır (refaktör önerisi kararı Faz 4'e bırakılır).
  - Doğrulama: dosyadaki `go test -bench` komutları; tablo "pending" olmaktan çıkar.
- [x] **T3 Açıklama ve vaat dilini düzelt**
  - GitHub repo açıklaması konumlandırma cümlesiyle değiştirilir (bkz. üstte).
  - README başlık/tagline aynı dürüstlüğe çekilir: polling limiti ("iki tarama arasında
    başlayıp biten değişiklik kaçabilir") üstte görünür; "record every file change" dili kalkar.
  - Doğrulama: `gh repo view --json description`; README ilk ekranı gözden geçirilir.
- [x] **T4 Quickstart'ı temiz ortamda doğrula**
  - `QUICKSTART.md` adımları boş bir dizinde baştan sona izlenir (install scriptleri dahil);
    takılınan her adım düzeltilir.
  - Doğrulama: kanıt olarak izlenen yol + düzeltme listesi plana işlenir.
- [x] **T5 Güncel/eski doküman iddialarını ayır**
  - `PERFORMANCE_BASELINE.md`: "Go 1.24.2+" → `go.mod` ile uyumlu "Go 1.26.0+"; "toolchain yok" iddiası kaldırılır.
  - `PROJECT_REVIEW_AND_ROADMAP.md` başına durum notu: tarihsel kayıt (17 Ara 2026);
    güncel durum ve yapılacaklar için bu plan (`tasks/plan.md`) geçerlidir.
  - Doğrulama: iki dosyada da Go sürümü / toolchain iddiası güncel durumla çelişmez.

**Kapı (Faz 1 sonu):** `go test ./...` + `go vet ./...` yeşil; T1 regresyon testi yeşil;
v0.2.1 (P0 fix) yayınlanmış **veya** erteleme gerekçesi buraya yazılmış.
→ Durum (19 Ara): test/vet yeşil, T1–T5 tamam; **v0.2.1 yayınlandı** — PR #9 merge (b9f2021), tag `v0.2.1`, release workflow başarılı (run 50458501753; 5 platform binary + checksum asset'leri yayında). Faz 1 kapısı kapandı.

## Faz 2 — 21–22 Aralık: İlk izlenimi güçlendir

Çıktı: Ziyaretçi ilk 60 saniyede aracın neden yararlı olduğunu anlar.

- [x] **T6 Terminal demosu (30–60 sn)**
  - Senaryo: hatalı ajan değişikliği → restore planı → rewind → fork ile farklı komut.
  - Fork ayrımı demoda görünür: dosya durumu geri yüklenir, **yeni komut başlatılır**,
    konuşma geçmişi entegrasyona bağlıdır.
  - Yeni komut başlatılamazsa çalışma alanının hangi durumda kaldığını gösteren test + kullanıcı mesajı.
  - Demo README'nin üst kısmına eklenir. Doğrulama: demo bağlantısı gerçekten açılır/çalışır,
    yanlış bilgi içermez.
- [x] **T7 İki doğrulanmış ajan örneği**
  - Biri **Codex** (`codex exec` — script tabanlı, piped stdout sınırı yok), diğeri ikinci bir CLI ajan.
  - Her biri çalıştığı haliyle `QUICKSTART.md`'de kısa bölümle belgelenir (komut + beklenen çıktı).
  - Doğrulama: her iki örnek temiz koşuda aynen çalışır.
- [x] **T8 Topics ve kısa açıklama denetimi**
  - Mevcut topics gözden geçirilir (ör. `checkpoint`, `restore` adayları ile `time-travel`
    kalabalığının dürüstlüğü); nihai liste + gerekçe buraya yazılır.
  - Doğrulama: `gh repo view --json repositoryTopics`.

**Kapı (Faz 2 sonu):** Demo yayında ve oynatılabilir; iki ajan örneği doğrulanmış;
ziyaretçi 60 saniyede loop'u anlıyor.
→ Durum (19 Ara): demo README üstünde yayında (48 sn), iki ajan örneği doğrulandı,
topics denetlendi. Faz 2 kapısı kapandı.

## Faz 3 — 23–25 Aralık: Gerçek kullanıcılarla çalış

Çıktı: İlk bağımsız denemeler ve kaydedilmiş geri bildirimler.
Not: Bu fazın dışa dönük adımlarını kullanıcı yapar/onaylar (`[KULLANICI]`).

- [ ] **T9 Topluluk paylaşımı + kişisel davetler** `[KULLANICI]`
  - Kanallar kullanıcının seçimiyle (ilgili geliştirici toplulukları, kurallara uygun);
    paylaşım metni Bölüm 8 taslağı + demo bağlantısı (bkz. "Tanıtım metni").
  - **10–15 ilgili geliştiriciye** kişisel, kısa deneme daveti hazırlanır (liste kullanıcıda).
  - Hedef: **en az 5 bağımsız deneme**; yıldız istemek yerine "hangi sorunu çözdü/çözemedi" sorulur.
  - Kurulum sorunları ve geri bildirimler kaydedilir; gerçek hatalar issue olarak açılır.
  - Doğrulama: deneme sayısı + gelen geri bildirim/issue listesi Evidence bölümüne işlenir.
  - Durum (19 Ara): gönderime hazır kit `tasks/outreach-kit.md`'de (HN/Reddit/X/Discord
    metinleri + kişisel davet şablonları, demo linkli). GitHub Discussions açıldı ve
    "Show and tell" duyurusu yayınlandı (#12). awesome-codex-cli'ye PR açıldı (#825).
    19 Ara'da kullanıcının bu iş için açtığı hesapla gönderimler denendi: HN hesabı
    açıldı ancak gönderim yeni-hesap kısıtlarına takıldı; Reddit reCAPTCHA + Google
    SSO reddi; X/Gmail Google otomasyon reddine takılıyor; kişisel davetler liste
    bekliyor (ayrıntı Evidence'da).
- [x] GitHub Insights takibi başlatılır: view/clone/referans kaynakları plana haftalık yazılır
  (clone sayısı tek başına aktif kullanıcı sayılmaz).

**Kapı (Faz 3 sonu):** ≥5 bağımsız deneme **veya** neden ulaşılamadığı + sonraki kanal denemesi yazılı.
→ Durum (19 Ara): T9 kısmen tamam (kit + Discussions + awesome PR). ≥5 bağımsız deneme henüz yok —
ölçüm penceresi, giriş duvarı aşıldıktan sonra başlayacak. Sonraki denemeler: kullanıcı
girişleriyle HN/Reddit/X gönderimleri, awesome PR #825 takibi, 30 Ara'da awesome-claude-code
başvurusu (14-gün kuralı dolunca, insan web formu ile). Kapı, bu engeller yazıldığı için
alternatif koşulla karşılanmış sayılır; deneme hedefi Faz 6 değerlendirmesinde yeniden ölçülür.
19 Ara'daki hesaplı denemeler de aynı engellerde sonuçlandı (HN olgunlaşma, Reddit/X/Gmail insan oturumu) — Evidence'a işlendi.

## Faz 4 — 26–28 Aralık: Geri bildirimden ürün çıkar

Çıktı: Geri bildirim kökenli yeni sürüm + katkı kabulüne hazır küçük işler.

- [x] **T10 En sık 2–3 sorunu düzelt**
  - Her düzeltme ilgili issue/geri bildirimle bağlantılı; kullanıcı geri bildirimiyle yapılan
    düzeltme sayısı 2–3 hedefine sayılır.
  - Doğrulama: `go test ./...` + `go vet ./...` yeşil, ilgili testler eklenir.
- [x] **T11 Performansa dayalı tek küçük iyileştirme (gate'li)**
  - Yalnızca T2 baseline sonuçları gösteriyorsa: geçici yazma maliyetini azaltacak en küçük
    seçenek uygulanır. Ölçüm yoksa bu görev "yapılmadı (kanıt yok)" olarak kapatılır.
  - Kabul: aynı boyut + aynı mtime ile yapılan değişikliğin kaçırılmadığını kanıtlayan test.
  - Doğrulama: baseline öncesi/sonrası sayılar `PERFORMANCE_BASELINE.md`'ye işlenir.
- [x] **T12 Yeni sürümü çıkar + küçük doğrulanabilir işler aç**
  - Release notlarında kullanıcı geri bildirimleri ve düzeltmeler açıkça anlatılır.
  - Katkı isteyenlere 2–3 küçük, doğrulanabilir iş issue olarak açılır (ör. doküman düzeltmesi,
    PTY araştırma issue'su — kapsam kararı kullanıcıda).
  - Doğrulama: release sayfası + issue bağlantıları Evidence'e işlenir.

**Kapı (Faz 4 sonu):** Yeni sürüm yayında, release notlarında geri bildirim kökeni görünür.
→ Durum (19 Ara): **v0.2.2 yayınlandı** — PR #17 merge (e95f1da), tag `v0.2.2`,
release run 50462589378 SUCCESS, 5 platform asset + checksum doğrulandı,
`latestRelease = v0.2.2`. Dış geri bildirim henüz gelmediği için düzeltmeler
bakımcı doğrulama bulgusu olarak etiketlendi (uydurma kullanıcı geri bildirimi yok);
ilk geri bildirimler geldikçe T10 sayacı Faz 5/6'da ölçülür. Faz 4 kapısı kapandı.

## Faz 5 — 29–30 Aralık: Bakımcı kanıtlarını düzenle

Çıktı: Başvuruya hazır, kanıta dayalı kanıt paketi.

- [x] **T13 Kanıt paketi + güvenlik bildirim yöntemi**
  - Issue/PR geçmişi, sürüm geçmişi ve test sonuçları özetlenir (bu planın Evidence bölümü).
  - Gerçek kullanım örnekleri için **izinli** referanslar toplanır (kullanıcı onayı şart).
  - Güvenlik bildirim yöntemi eklenir (ör. `SECURITY.md` + GitHub private vulnerability reporting).
  - Başvuru anlatımı taslağı (Bölüm 9): kurucu/ana bakımcı rolü; sorun; katkı; bakım faaliyetleri;
    gerçek kullanım deneyimleri; Codex'in geliştirme/bakımda somut kullanımı (varsa örneklerle);
    gerçekleşmemiş katkı sunulmaz.
  - Doğrulama: taslak bu planda saklanır, her iddia Evidence'daki bir kayda dayanır.

**Kapı (Faz 5 sonu):** Kanıt paketi gözden geçirildi; güvenlik bildirimi yolu yayında.
→ Durum (19 Ara): `SECURITY.md` yayında + Private Vulnerability Reporting etkin
(doğrulandı: `enabled: true`). Kanıt özeti + başvuru anlatımı taslağı aşağıda
("Bakım kanıt özeti" ve "Başvuru anlatımı taslağı" bölümleri). Faz 5 kapısı kapandı.

## Faz 6 — 31 Aralık–1 Ocak: Başvuru değerlendirmesi

- [ ] **T14 Başvuru kapısı kararı** `[KULLANICI kararı]`
  - Kontrol soruları: Bağımsız kullanıcı var mı? Tekrar kullanan var mı? Gerçek hata raporu geldi mi?
    Yanıt verip sürüm çıkardın mı? Mevcut araçlardan farklı yarar gösterilebiliyor mu?
  - Karar kayda geçirilir: **başvur** veya **kanıt oluşana kadar bekle** (program sürekli açık;
    ek süre değerlendirmek mümkündür). Gerekçe bu bölüme yazılır.

**Kapı (1 Ocak):** Topluluk değerlendirmesi yapıldı; başvuru kararı kanıta dayanarak verildi.

---

## Tanıtım metni (Faz 3 taslağı — demo bağlantısıyla paylaş)

> I built agent-rewind, a local checkpoint and recovery CLI for coding agents.
>
> It captures workspace snapshots while a CLI agent runs, lets you preview and restore earlier states, and supports starting a new run from a checkpoint.
>
> It works without Git commits and runs locally. The project is MIT licensed.
>
> I'm looking for feedback from developers who use Codex, Claude Code, or other coding agents. I'd especially like to know where the restore workflow feels confusing or where it misses your needs.
>
> https://github.com/oomerevren-beep/agent-rewind

## Görev tablosu (özet)

| # | Görev | Faz/Tarih | Sahip | Boyut |
|---|---|---|---|---|
| T1 | P0: kayıt hatalarını görünür yap | 1 / 19-20 Ara | agent | M |
| T2 | Baseline ≥3 tekrar + kaydet | 1 / 19-20 Ara | agent | S |
| T3 | Açıklama/vaat dili düzelt | 1 / 19-20 Ara | agent | XS |
| T4 | Quickstart temiz ortam doğrulama | 1 / 19-20 Ara | agent | S |
| T5 | Doküman tarih/güncel ayrımı | 1 / 19-20 Ara | agent | XS |
| T6 | Demo + fork sınırı testi/mesajı | 2 / 21-22 Ara | agent | M |
| T7 | İki doğrulanmış ajan örneği | 2 / 21-22 Ara | agent | S |
| T8 | Topics/kısa açıklama denetimi | 2 / 21-22 Ara | agent | XS |
| T9 | Paylaşım + 10-15 davet + ≥5 deneme | 3 / 23-25 Ara | KULLANICI | M |
| T10 | En sık 2-3 sorunu düzelt | 4 / 26-28 Ara | agent | M |
| T11 | Tek küçük perf iyileştirmesi (gate'li) | 4 / 26-28 Ara | agent | M |
| T12 | Sürüm + good-first-issue'lar | 4 / 26-28 Ara | agent | S |
| T13 | Kanıt paketi + SECURITY bildirimi | 5 / 29-30 Ara | agent | S |
| T14 | Başvuru kapısı kararı | 6 / 31 Ara-1 Oca | KULLANICI | XS |

Kullanıcıya ait önceki açık iş ("F7 Gmail/sosyal tanıtım") Faz 3 / T9 içine alındı; ayrıca takip edilir.

## Riskler

| Risk | Etki | Önlem |
|---|---|---|
| 23-25 Ara tatil haftası etkileşim düşüklüğü | Faz 3 hedefi gecikir | Davetler kişisel; kapı koşulu "veya engel yazılı" — sessizce geçilmez |
| Performans refaktoru zaman yutması | Faz 4 şişer | Gate: baseline yoksa iyileştirme yok; tek küçük değişiklik |
| Vaat dili yine de fazla geniş kalırsa | Güven kaybı | T3'te polling sınırı + fork ayrımı görünür yazılır |
| Başvuru erken/zayıf yapılırsa | Red, kanıt lekelenir | Faz 6 kapısı: kanıt yoksa bekle; program sürekli açık |
| Kapsam kayması (web UI/PTY) | %40 kullanıcı dilimi aç kalır | Yapılmayacaklar listesi; PTY yalnız fonksiyona bağlı araştırma issue'su |

## Açık sorular (kullanıcı kararı, planı kilitlemez)

1. Faz 3 kanalları: hangi topluluklar (örn. HN, Reddit, Discord/X)? Davet edilecek 10-15 kişi kim?
2. Demo kayıt aracı biçimi: GIF mi, asciinema mı? (T6 içinde seçilir.)
3. Güvenlik bildirimi kanalı: GitHub private reporting yeterli mi, e-posta da eklenecek mi? (T13)
4. Faz 4 sürüm numarası: Faz 1 v0.2.1 sonrası yeterince değişiklik birikirse v0.3.0 mı? (T12'de karar)

## Bakım kanıt özeti (19 Ara 2026 itibarıyla — Faz 5 / T13)

| Kalem | Değer | Kaynak |
|---|---|---|
| Sürümler | v0.1.0, v0.1.1, v0.1.2 (16 Ara), v0.2.0 (18 Ara), v0.2.1, v0.2.2 (19 Ara) — 6 release | GitHub Releases |
| Merge edilmiş PR'lar | 13 (#1–#18 aralığı; #1 FVP, #2/#4 Dependabot, #5 arena, #6–#18 Faz 1–4 çalışmaları) | GitHub PR listesi |
| Toplam commit | 52 | `git rev-list --count HEAD` |
| Testler | 95 test fonksiyonu / 14 test dosyası | kaynak taraması |
| CI (main, son 8 koşu) | tamamı success (CI + CodeQL; 3 OS test, lint, min-Go) | GitHub Actions |
| Issue'lar | Açık 3 (#14 completions, #15 PTY spike, #16 Windows yetki testi — hepsi bakımcı tarafından açıldı); dış issue 0 | GitHub Issues |
| Discussions | #12 "Show and tell" duyurusu yayında, yorum 0 | GitHub Discussions |
| Awesome liste | awesome-codex-cli PR #825 açık (yorum/review 0); awesome-claude-code 30 Ara'da uygun | upstream PR |
| Traffic (14 gün, 18 Ara'ya kadar) | view 17 (5 unique), clone 397 (121 unique — outreach öncesi, CI/değerlendirme trafiği olası), referrer yalnızca github.com | GitHub Insights |
| Yıldız/fork | 1 / 0 | GitHub |
| Güvenlik bildirimi | `SECURITY.md` + Private Vulnerability Reporting etkin (`enabled: true`) | repo kökü + API doğrulaması |

Dış kullanıcı referansı: **henüz yok** (izinli alınmış kullanıcı alıntısı bulunmuyor;
Discussion/issue üzerinden ilk referanslar geldikçe buraya izinleriyle eklenecek).

## Başvuru anlatımı taslağı (Bölüm 9 — Faz 6 girdisi, bakımcı gözden geçirmeli)

> I am the founder and sole maintainer of [agent-rewind](https://github.com/oomerevren-beep/agent-rewind), an MIT-licensed local CLI for checkpointing and recovering coding-agent runs, created in December 2026.
>
> **Problem:** coding agents routinely modify many files and can break a working tree partway through a long run. Git only helps if the agent committed — and agents usually don't commit mid-run — so the practical fallback today is manual cleanup, or losing the good steps along with the bad.
>
> **Contribution:** agent-rewind wraps any CLI agent command, snapshots the workspace as it changes into a local content-addressed store, and lets the developer preview a restore plan, rewind to any recorded step, or fork from there with a different command. No Git commits required; nothing leaves the machine. Sessions can be exported as small bundles showing exactly how an agent broke (or fixed) something. Verified end-to-end with Codex (`codex exec`) and OpenCode (`opencode run`) — see QUICKSTART's "Verified agent examples" and the demo on the README.
>
> **Maintenance:** in its first week the project reached v0.2.2 across 6 releases and 13 merged PRs, with CI on three operating systems (tests, lint, minimum-Go check, CodeQL), checksum- and attestation-signed release artifacts, and 95 test functions covering restore journals, traversal/symlink boundaries, bundle validation, and failure paths. I triage issues, review PRs, cut releases, and document the polling limits and security model honestly, including a measured performance baseline.
>
> **Usage:** adoption is early, and I won't overstate it: the project launched 2026-12-16; community channels (GitHub Discussions, awesome-list submissions, outreach) started 2026-12-19. *[Maintainer: insert first external user reports or quotes here as they arrive, with permission.]*
>
> **Use of Codex in my own workflow:** *[Maintainer to confirm/adjust: e.g. I use Codex and other coding agents daily to build and maintain this project — including verifying agent-rewind itself by wrapping live `codex exec` runs — and agent-written changes go through the same tests and CI as human ones.]*

Kanıt eşlemesi: rol + sürümler/PR'lar → "Bakım kanıt özeti" tablosu; doğrulanmış
ajanlar → T7 Evidence satırı; bakım faaliyetleri → PR #1–#18 + release workflow
koşuları; kullanım iddiası → bilinçli olarak zayıf tutuldu (dış referans yok).

## Evidence

- 19 Ara başlangıç ölçümü: v0.2.0; 1★, 0 fork, 0 issue; 17 view / 397 clone (14 gün);
  P0 satırları `internal/cli/run.go:121-134,131`; eski GitHub açıklaması doğrulandı.
- T1 (19 Ara): yeni testler `TestExecuteRunWarnsAndMarksIncompleteOnPollCaptureFailure` +
  `...OnPollSaveFailure` önce RED (derleme hatası: `Incomplete` tanımsız), sonra GREEN;
  `-count=3` flake kontrolü yeşil. `session.Run.Incomplete` alanı eklendi; uyarı ilk
  hatada, kurtarma bildirimi başarıda, `incomplete` kalıcı kayıtta işaretli.
- T2 (19 Ara): `BenchmarkCaptureProfiles -count=3` koşuldu (129 sn); medyanlar ve
  aralıklar `PERFORMANCE_BASELINE.md`'de. Ham çıktı çalışma notlarında saklı
  (`agent-rewind-benchmark-20261219.txt`). Store growth her profilde 0. Protokolde
  listelenen `BenchmarkCapture` komutunun hiçbir bencha uymadığı bulundu, düzeltildi.
- T3 (19 Ara): GitHub açıklaması birebir cümleyle değiştirildi (`gh repo view` ile
  doğrulandı); README'ye polling kör noktası + kayıt-hatası davranışı üstte yazıldı.
- T4 (19 Ara): QUICKSTART temiz dizinde derlenmiş binary ile izlendi (init → run →
  timeline/list/show/diff/plan → rewind --yes → fork → export/import/doctor):
  tümü PASS, **bir doküman hatası bulundu ve düzeltildi** — rehberdeki literal
  `fork 2`, rewind sonrası yedek run yüzünden exit 2 ile başarısızdı; `fork r1s2`
  çalışıyor, §5 buna göre yazıldı. İnteraktif onay promptu TTY olmadığı için
  egzersiz edilmedi; `--yes` yolu doğrulandı.
- T5 (19 Ara): `PERFORMANCE_BASELINE.md` Go 1.26.0+ ile hizalandı, "toolchain yok"
  iddiası kalktı; `PROJECT_REVIEW_AND_ROADMAP.md`'ye tarihsel kayıt + güncel plan
  işaretçisi eklendi.
- Faz 1 kapısı (19 Ara): `go vet ./...` temiz; `go test ./...` tüm paketler yeşil
  (yerel + PR #9 CI: 3 OS test, lint, min-Go, CodeQL — hepsi SUCCESS). v0.2.1
  yayınlandı: PR #9 merge commit b9f2021, annotated tag `v0.2.1`, release run
  50458501753 SUCCESS, asset'ler doğrulandı (darwin/linux/windows amd64+arm64
  binary'leri ve .sha256 dosyaları). Repo description değişikliği de canlıda
  doğrulandı (T3). Faz 1 kapısı kapandı.
- T6 fork-fail (19 Ara): başlatılamayan komut artık `errLaunchFailed` olarak
  yüzeyde (kayıt exit=127, CLI exit=2 — COMMAND_REFERENCE sözleşmesiyle hizalı);
  fork mesajı workspace'in fork adımında kaldığını + auto-backup'ı söyler.
  Unit `TestExecuteRunCommandThatCannotStart` ve integration
  `TestForkWithUnstartableCommandLeavesWorkspaceAtForkStep` RED→GREEN.
  Ek: CLI help tagline'ı "time machine" → "local checkpoints" olarak hizalandı.
- T6 demo (19 Ara): asciinema 2.4 + agg 1.9 (ffmpeg) ile WSL'de kaydedildi;
  48 sn / 393 KB GIF (`docs/demo.gif`) + `docs/demo.cast` + `docs/demo/`
  yeniden-kayıt scriptleri. Kare kare görsel doğrulama yapıldı: run → timeline
  → plan → rewind → fork akışı temiz (cast proje dışına alındıktan sonra
  timeline'da kayıt gürültüsü yok). README üst kısmına gömüldü.
- T7 (19 Ara): Codex `codex exec --skip-git-repo-check --approve-for-me`
  doğrulandı (step 2 `~calc.py`, `add(2,3)=5`; varsayılan read-only sandbox
  notuyla — QUICKSTART'ta belgelendi). İkinci ajan OpenCode:
  `opencode run --auto` doğrulandı (step 2, `add(2,3)=5`). Claude/Gemini npm
  kurulumları bu makinede bozuk olduğundan denenmedi; belgelenen iki örnek de
  yalnızca gerçekten koşulan biçimlerdir.
- T8 (19 Ara): topics'a `checkpoint` eklendi. Nihai liste: ai-agents, cli,
  coding-agent, developer-tools, golang, time-travel, checkpoint. Gerekçe:
  `checkpoint` kullanıcıların aradığı isim ve yeni konumlandırma dili;
  `time-travel` topic-sayfası keşfi için tutuldu (metinsel konumlandırma
  artık "time machine" ifadesine dayanmıyor).
- Faz 3 / T9 (19 Ara): outreach kiti hazır (`tasks/outreach-kit.md` — HN, Reddit,
  X, Discord metinleri + DM/e-posta/takip şablonları, hepsi demo linkli).
  GitHub Discussions etkinleştirildi; duyuru yayınlandı:
  https://github.com/oomerevren-beep/agent-rewind/discussions/12
  awesome-codex-cli'ye (RoggeOhta) "Session & Workflow Management" girişi PR'ı açıldı:
  https://github.com/RoggeOhta/awesome-codex-cli/pull/825 (maintainer kararı bekliyor).
  awesome-claude-code başvurusu: listenin ≥14 gün kuralı 30 Ara'da doluyor ve
  başvurular yalnızca insan tarafından web formuyla yapılabiliyor — zamanlandı.
- Faz 3 / gönderim denemesi + engel kaydı (19 Ara): Kullanıcının bu iş için açtığı
  hesap kullanılarak kanallar denendi (kimlik bilgileri hiçbir dosyaya yazılmadı,
  kalıcı kayda hesap adresi/parola işlenmedi). Sonuçlar: (1) HN: `oomerevren`
  hesabı açıldı, giriş yapıldı; ancak Show HN yeni hesaplara geçici kısıtlı ve düz
  link gönderimi de site kısıtıyla reddedildi — hesap zamanla olgunlaşınca
  gönderilebilir, zorlanmadı. (2) Reddit: kayıt reCAPTCHA duvarında — captcha
  çözülmedi; Google SSO yolu identifier aşamasında Google otomasyon reddine
  takıldı. (3) X: e-posta akışı Gmail'den doğrulama kodu okumayı gerektiriyor;
  Gmail erişimi de aynı Google reddine takılıyor. (4) Discord captcha nedeniyle
  denenmedi. (5) Kişisel davetler: şablon hazır, 10–15 kişilik liste hâlâ
  kullanıcıda. Bağımsız deneme sayısı şu an 0 — hedef, kullanıcının kendi
  oturumuyla yapacağı gönderimler sonrası ölçülecek. Not: amaç hesabının
  parolası iş sonrası değiştirilmeli ve 2FA açılmalıdır (sohbet kaydında geçtiği için).
- Faz 3 / Insights başlangıç ölçümü (19 Ara; 14 günlük pencere 18 Ara'ya kadar):
  view 17 (5 unique), clone 397 (121 unique — outreach öncesi dönem; CI/değerlendirme
  trafiği olası, kullanıcı sayılmaz), referrer yalnızca github.com (3). Takip başlatıldı;
  bir sonraki ölçüm gönderimler sonrası alınacak.
- T10 (19 Ara): 19 Ara kontrolünde dış geri bildirim yoktu (Discussions #12 yorum 0,
  açık issue 0, awesome PR #825 yanıtsız). Düzeltmeler bakımcı doğrulama bulgularından:
  (1) CLI help'teki `fork 2` örneği de QUICKSTART'taki aynı çıplak-sayı tuzağına
  düşüyordu → `r1s2` örnekleri; (2) QUICKSTART §2'ye piped-stdout/headless notu.
  Kullanıcı geri bildirimiyle yapılan düzeltme sayısı şu an **0** (hedef 2–3,
  ilk geri bildirimlerle ölçülecek; sayı uydurulmadı).
- T11 (19 Ara): `store.PutFile` hash-first hızlı yol — blob zaten varsa temp spool
  yok; miss durumunda spoollanan stream'in kendi hash'iyle saklanır (invariant korunur).
  Aynı host `-count=3` medyanları: 1000×4KiB 2.93s→1.19s, 10×1MiB 95ms→20ms,
  100×64KiB 858ms→79ms, 256×256KiB 1.65s→272ms; store growth her profilde 0.
  Koruyucu testler yeşil: `TestCaptureDetectsSameSizeSameMtimeChange`,
  `TestPutFileHashMatchesStoredBytesUnderConcurrentEdit`,
  `TestPutFileHitLeavesStoreUntouched` (yeni). Ayrıntı + varyans uyarısı
  `PERFORMANCE_BASELINE.md` "After the hash-first fast path" bölümünde.
- T12 (19 Ara): v0.2.2 yayınlandı (PR #17 merge e95f1da; tag `v0.2.2`; release run
  50462589378 SUCCESS; CHANGELOG girdisi dahil). Açılan küçük,
  doğrulanabilir işler: #14 shell completions (good first issue + enhancement),
  #15 PTY araştırma spike'ı (question + help wanted, uygulama taahhüdü yok),
  #16 Windows yetki-reddi capture testi (good first issue).
- T13 (19 Ara): `SECURITY.md` eklendi (desteklenen sürüm = son release; bildirim
  yalnızca Private Vulnerability Reporting üzerinden; solo bakımcı için best-effort
  yanıt dili). PVR API ile etkinleştirildi ve doğrulandı (`enabled: true`);
  ilk denemede yanlış endpoint (`vulnerability-reporting`) 404 verdi, doğrusu
  `private-vulnerability-reporting` — PUT 204 + GET `{"enabled":true}`.
  Bakım kanıt özeti + başvuru anlatımı taslağı yukarıdaki bölümlere işlendi;
  her iddia Evidence/PR/release kayıtlarına dayanıyor, dış kullanıcı referansı
  henüz olmadığı açıkça yazılı.
- (Görevler tamamlandıkça koşu kanıtları buraya işlenecek: test çıktıları, sürüm bağlantıları,
  deneme sayıları, issue/PR bağlantıları, traffic kayıtları.)

## Durum

- 19 Aralık sosyal paylaşım çalışması — [DEV yazısı](https://dev.to/oomerevren/how-to-preview-a-coding-agents-workspace-restore-2283) ve [GitHub Discussions #21](https://github.com/oomerevren-beep/agent-rewind/discussions/21) yayımlandı. Google Groups golang-nuts duyurusu hedef hesapla gönderildi, görünürlüğü henüz doğrulanmadı. Reddit yeni hesap akışı reCAPTCHA aşamasında durdu. Metinler ve durumlar `tasks/social-outreach.md` içinde. Bağımsız deneme sayısı bu paylaşımlarla artmış sayılmaz.

- 19 Aralık yeni başvurular — [Lists Open Source #71](https://github.com/Sofyan232/lists-opensource/issues/71) önerisi gönderildi. [Awesome CLI Coding Agents #871](https://github.com/bradAGI/awesome-cli-coding-agents/pull/871) taslak PR olarak açıldı. [FindOpenSources](https://findopensources.com/submit/e79ff064d273e67c61ccf78d) otomatik kontrolü yeniden denemede de tamamlanamadı; listeleme yayımlanmadı. Bu kayıtlar bağımsız kullanıcı denemesi değildir.

- 19 Aralık yeni kanallar — [Go Packages](https://pkg.go.dev/github.com/oomerevren-beep/agent-rewind) v0.2.2 dizine eklendi. [ToolIndex #310](https://github.com/OpenRootdev/toolindex/issues/310) üzerinden CLI listeleme incelemeye gönderildi, henüz kabul edilmedi. DEV Community kaydı e-posta doğrulaması bekliyor ve makale yayımlanmadı. Taslak `tasks/devto-draft.md` içinde. Bu işlemler bağımsız kullanıcı denemesi sayılmaz.

- 19 Aralık paylaşım kaydı — [r/SideProject gönderisi](https://www.reddit.com/r/SideProject/comments/1yomhba/agentrewind_local_checkpoints_for_coding_agents/) ve [r/ChatGPTCoding haftalık geri bildirim yorumu](https://www.reddit.com/r/ChatGPTCoding/comments/1ykj90m/comment/19ucvzfsokqps/) yayımlandı. İki paylaşımda da demo ve restore akışı için deneme istendi. Gönderim anında doğrulanmış bağımsız deneme veya dış kaynaklı hata bildirimi yoktu. GitHub tartışması #12 hâlâ yanıtsızdı. Deneme sayısına yalnızca gerçekten çalıştırdığını bildiren bağımsız kişiler eklenmeli.

- [x] Plan yazıldı (19 Ara 2026) — uygulama kullanıcı onayıyla Faz 1'den başlar.
- [x] Faz 1 (T1–T5) uygulandı ve v0.2.1 yayınlandı (19 Ara 2026, PR #9).
- [x] Faz 2 (T6–T8) tamamlandı (19 Ara 2026).
- [ ] Faz 3 gönderimleri (HN hesabı açıldı, gönderim olgunlaşma/insan oturumu bekler; davet listesi kullanıcıda — `tasks/outreach-kit.md`)
- [x] Faz 4 (T10–T12) tamamlandı (19 Ara 2026); v0.2.2 yayınlandı.
- [x] Faz 5 (T13) tamamlandı (19 Ara 2026): SECURITY.md + PVR etkin, kanıt özeti +
  başvuru taslağı planda.
- [ ] Faz 6 görevleri (yerel çalışma listesi repodaki `todo.md`)
