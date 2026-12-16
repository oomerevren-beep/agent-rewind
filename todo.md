# Goal
agent-rewind MVP: tek binary Go CLI — otonom kodlama ajanının dosya değişikliklerini içerik-adresli snapshot'larla kaydedip tek komutla geri sarma (rewind) ve farklı komut/model ile dallanma (fork) sağlayan açık kaynak aracı.
Teslim: C:\Users\ömer\agent-rewind (kaynak + testler + README + demo), doğrulanmış binary, (kullanıcı onayıyla) GitHub repo yayını.

# Fazlar
- [x] F0 — Ortam + repo iskeleti (Go 1.26.4, git init, GitHub: oomerevren-beep)
- [x] F1 — Çekirdek: içerik-adresli store + snapshot manifest + diff (TDD: önce test RED, commit f0282d8)
- [x] F2 — `rewind run -- <cmd>`: sarmalayıcı, canlı çıktı kaydı, polling ile adım snapshot'ları, koşu kaydı (session/steps/log)
- [x] F3 — `rewind list|show|timeline`, `rewind <adım>` (geri sar), `rewind fork <adım> -- <cmd>`
- [x] F4 — `rewind ui` (Bubbletea TUI + prompt fallback) + `rewind export/import` (.rewind paketi, tar.gz) + doctor
- [x] F5 — Testler yeşil + coverage, `go vet`, demo script, README/LICENSE/CONTRIBUTING, 5 platform release binary derleme
- [x] F6 (yerel) — Checkpoint commit'ler tamam; GitHub push/repo oluşturma kullanıcı onayı bekliyor
- [ ] F7 — (Sonra) Kullanıcının tanımlayacağı Gmail ile sosyal medya tanıtımı (computer use) — kullanıcı sırası bekleniyor

# Evidence
- F1: RED compile fail -> GREEN; store 65.1% / snapshot 81.8% / session 68.6% coverage
- E2E: tests/integration_test.go TestEndToEnd PASS 12s (record->rewind->backup undo->fork->export/import->doctor->exit-code 3)
- Canlı smoke: timeline 5 adım doğru; `rewind 1 --yes` baseline restore; r2s1 backup undo; fork parent kaydı; export->fresh import->goto main.txt="modified by agent"
- Demo: scripts/demo.ps1 exit 0; cross-compile win/linux/darwin (amd64+arm64) hepsi OK ~4MB; go vet+gofmt temiz
- Bug bulunan+düzeltildi: parseBareRef `--yes` düşürüyordu (r2s1 dalı)

# Blockers
- GitHub yayını için kullanıcı onayı (dış eylem)
- F7 için Gmail tanımı kullanıcıdan beklenecek

# Recitation
Goal: agent-rewind MVP hazır (yerel). Sıradaki: kullanıcı onayı ile GitHub public repo + push; sonra F7 tanıtım.
