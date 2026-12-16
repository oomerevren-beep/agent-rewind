# Goal
agent-rewind MVP: tek binary Go CLI — otonom kodlama ajanının dosya değişikliklerini içerik-adresli snapshot'larla kaydedip tek komutla geri sarma (rewind) ve farklı komut/model ile dallanma (fork) sağlayan açık kaynak aracı.
Teslim: C:\Users\ömer\agent-rewind (kaynak + testler + README + demo), doğrulanmış binary, (kullanıcı onayıyla) GitHub repo yayını.

# Fazlar
- [x] F0 — Ortam + repo iskeleti (Go 1.26.4, git init, GitHub: oomerevren-beep)
- [ ] F1 — Çekirdek: içerik-adresli store + snapshot manifest + diff (TDD: önce test RED)
- [ ] F2 — `rewind run -- <cmd>`: sarmalayıcı, canlı çıktı kaydı, polling ile adım snapshot'ları, koşu kaydı (session/steps/log)
- [ ] F3 — `rewind list|show|timeline`, `rewind <adım>` (geri sar), `rewind fork <adım> -- <cmd>`
- [ ] F4 — `rewind ui` (etkileşimli zaman çizelgesi seçici) + `rewind export/import` (.rewind paketi, tar.gz)
- [ ] F5 — Testler yeşil + coverage, `go vet`, demo script, README/LICENSE/CONTRIBUTING, release binary derleme
- [ ] F6 — Checkpoint commit'ler, PR-ready özet (push/repo oluşturma: kullanıcı onayı ile)
- [ ] F7 — (Sonra) Kullanıcının tanımlayacağı Gmail ile sosyal medya tanıtımı (computer use) — kullanıcı sırası bekleniyor

# Evidence
- F0: go1.26.4 windows/amd64, git 2.52, gh 2.95, gh auth oomerevren-beep OK

# Blockers
- none (F7 için Gmail tanımı kullanıcıdan beklenecek)

# Recitation
Goal: agent-rewind MVP (tek binary, snapshot+rewind+fork). Sıradaki: F1 TDD RED testleri.
