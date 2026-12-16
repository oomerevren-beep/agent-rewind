# agent-rewind — Faz Faz MVP Planı

## Tek cümle
Otonom bir kodlama ajanının yaptığı her dosya değişikliğini, çalıştırdığı terminal komutunu ve karar adımını
yerel olarak kaydedip; ajan bir şeyi bozduğunda tek komutla geriye sarmanı ve oradan farklı bir model/prompt
ile dallanmanı (fork) sağlayan açık kaynak CLI aracı.

## Neden şimdi / boşluk
Gözlem araçları (Langfuse vb.) API logu + token maliyeti gösterir; dosya sistemi/git durumunu ajan adımlarıyla
senkronize geri saramaz. Git, ajan commit atmadığı sürece ara adımları kaçırır. Gerçek acı: ajan 15 dk çalışıp
12 dosyayı değiştirir, 8. adımda yanlış mimari kararla projeyi bozar — geliştirici `git reset --hard` ile her
şeyi çöpe atar ya da elle temizler.

## Tasarım kararları (MVP)
- **Dil: Go** — tek statik binary (`rewind.exe`), sıfır runtime bağımlılığı, `go install`/release indirme.
  (Rust'a göre daha hızlı MVP; TUI için harici bağımlılık gerekmeden stdlib tabanlı etkileşimli seçici.)
- **Snapshot:** `.rewind/` altında **içerik-adresli store** — her dosya SHA-256 hash'iyle `store/<ab>/<hash>`
  olarak saklanır; manifest (JSON) adım başına `yol -> {hash,size,mode}` tutar. Aynı içerik tek kez saklanır
  (dedup), git'e dokunmaz, commit istemez.
- **Adım (step) üretimi:** `rewind run -- <cmd>` komutu çalıştırır, çıktıyı canlı ekrana + koşu loguna yazar;
  çalışırken dosyaları periyodik tarar (`--interval`, varsayılan 1s). Değişiklik algılanan her tarama bir adım
  olur. Komut yapay zekâ ajanı (`claude`, `codex`, `aider`...) da olabilir, herhangi bir süreç de — araç
  modele/CLI'a bağımlı değildir.
- **Geri sarma (rewind):** Seçilen adımın manifest'i çalışma ağacına uygulanır: eklenenler silinir,
  değiştirilen/silinenler geri yazılır. Varsayılan güvenli: önce o anın otomatik yedeğini adım olarak kaydeder.
- **Dallanma (fork):** Geri sar + yeni komutu yeni koşu olarak başlat (`parentStep` bağlantısıyla).
- **Paylaşılabilir paket:** `rewind export <adım>` -> `.tar.gz` (manifest zinciri + blob'lar + koşu logu).
  `rewind import <paket>` doğrulayıp `.rewind/imports/` altına açar; PR'a bakiye eklenebilir tek dosya.
- **Hariçlemeler:** `.rewind`, `.git`, `node_modules`, `.venv`, `target`, `dist` vb. varsayılan hariç;
  `.rewindignore` (gitignore benzeri satır listesi) desteklenir.

## Komut seti (MVP)
| Komut | Açıklama |
|---|---|
| `rewind init` | `.rewind/` yapısını başlatır |
| `rewind run -- <cmd...>` | Komutu sarar, adımları kaydeder; `--interval 500ms`, `--name` |
| `rewind list` | Koşular + adımlar tablosu |
| `rewind timeline` | Adım adım ağaç (değişen dosyalar, zaman) |
| `rewind show <adım>` | Bir önceki adıma göre diff özeti (+ koşu logu kuyruğu) |
| `rewind <adım>` / `rewind goto <adım>` | Dosyaları o adıma geri sarar (`--yes` onaysız) |
| `rewind fork <adım> -- <cmd...>` | Adıma dönüp yeni komutu başlatır |
| `rewind ui` | Etkileşimli zaman çizelgesi seçici (ok tuşları/sayı + eylem menüsü; TTY yoksa metin modu) |
| `rewind export <adım> --out x.rewind.tar.gz` | Paylaşılabilir oturum paketi |
| `rewind import <paket>` | Paketi doğrula + içe aktar, özet bas |
| `rewind doctor` | Ortam/store/snapshot bütünlüğü kontrolü |

Adım kimliği: koşu scope'unda artan numara (`3`) veya global kısaltılabilir id (örn. `r1s3`, ilk 8 hash karakteri).

## Fazlar
- **F0** iskelet+plan ✔
- **F1** store/snapshot/diff çekirdeği (TDD RED→GREEN)
- **F2** run sarmalayıcı + polling adımlar + log kaydı
- **F3** list/show/timeline/goto/fork
- **F4** ui + export/import + doctor
- **F5** entegrasyon testi (sahte ajan), coverage, demo, README, release binary'ler (win/linux/mac)
- **F6** checkpoint commit'ler + PR hazır özet; GitHub yayını kullanıcı onayıyla

## Bilinen sınırlar (dürüst MVP notu)
- Adım çözünürlüğü polling aralığı kadardır (ajan içi "düşünme" adımları yakalanmaz; dosya durumu yakalanır).
- Çok büyük repolarda (GB'lar) tam tarama pahalıdır — her tarama içerikleri akışla yeniden hash'ler
  (mtime+size önbelleği bilinçli olarak yok: aynı boyutlu, mtime'ı korunmuş değişim kaçırılmamalı),
  yine de `node_modules` vb. hariç tutulur.
- SQLite yok; JSON manifest'ler MVP için yeterli, ölçekte sorun olursa gömülü store'a geçilir.
- İkili/sembolik link dosyalar: içerik hash'lenir, link hedefi restore'da aynen yazılmaz (MVP sınırı).

## Sertleştirme notları (dış inceleme sonrası)
- Restore symlink üzerinden dışarı yazmaz: üst dizin zincirinde symlink varsa restore reddedilir;
  hedef dosya symlink ise unlink edilip düzenli dosya olarak yazılır (hedefe asla yazılmaz).
- Dosya izin bitleri ve mtime restore'da geri uygulanır; diff mode-only değişikliği de yakalar.
- Gizli dosya adları (`.env`, `*.key`/`*.pem`, `id_rsa`…) varsayılan olarak hiç yakalanmaz;
  `.gitignore` desenleri de saygı görür. Export hassas yol içeriyorsa uyarır.
- Bundle import boyut/adet sınırlarıyla staging alanında doğrulanır; doğrulanmadan store'a yazılmaz.
- `rewind prune` referanssız blob'ları temizler; `rewind doctor` hassas geçmiş + kullanılmayan blob uyarır.

## Sertleştirme tur 2 notları
- Restore/import, eski veya crafted manifestlerdeki korumalı yolları (` .env`, `.git/**`,
  default-excluded dizinler) `ValidatePath`+`IsProtectedPath` ile reddeder. `.gitignore` bilinçli
  olarak korumalı değildir (her manifestte meşru olarak bulunur; hassas koruma kodla zorlanır).
- `PutFile` tek-pass: hash, temp dosyaya yazılan byte'ların kendisinden hesaplanır (yarış yok).
- Prune fail-closed: bozuk session verisi silmeyi durdurur. `--older-than` retention + `--keep-last`.
- Workspace lock (`.rewind/lock`): run/restore/import/prune karşılıklı dışlanır.
- Import tamlığı: manifestlerin referans verdiği tüm blob'lar pakette veya store'da olmalı;
  zarf adımı staged adımla birebir eşleşmeli; `run.json` ID/komut tutarlı olmalı.
- Performans: `BenchmarkCapture` 100 dosya×4KiB ≈ 51ms/poll (i5-12450HX) — doğruluk için bilinçli maliyet.

## Sertleştirme tur 3 notları
- Manifest yolları kanonik `/` kullanır; `\` içeren yol **her platformda** reddedilir
  (Windows ayırıcı kaçamağı: `linkdir\evil.txt`, `.git\hooks\...`).
- Restore + import, kullanıcının `.gitignore`/`.rewindignore` desenine uyan yolları da reddeder.
- Hassas konumlar genişletildi: `.aws/.ssh/.kube/.docker/.gnupg` dizinleri, `credentials`,
  `kubeconfig`, `.kdbx/.keystore`. Koruma isim tabanlıdır; içerik desen taraması (bilinen
  token şekilleri) export/doctor uyarılarında yapılır — eşleşen sır asla basılmaz, DLP değildir.
- Prune envanteri tamdır: `runs/` altındaki her klasörde parse edilebilir `run.json` şarttır ve
  klasör adı kayıt ID'siyle eşleşmelidir; aksi halde fail-closed abort.
