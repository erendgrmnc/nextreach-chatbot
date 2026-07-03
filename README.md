# NextReach · Web Chatbot Contact Agent

**English** below · **Türkçe** için [aşağı inin](#turkce)

A landing-page chatbot that replaces the "Contact Sales" form. It answers the visitor's
question first, learns who they are and why they're reaching out, and turns the conversation
into a scored, sales-ready lead. A small admin view lets the team triage the day's requests.

**Live demo:** https://nextreach-case.vercel.app · **API docs:** https://nextreach-case.vercel.app/api/docs
· **Design docs:** [`docs/plan.md`](./docs/plan.md) + diagrams in [`docs/`](./docs/)

## Run it locally

One command with Docker Desktop (builds the image, starts Postgres 16 + the app):

```sh
scripts/deploy-local.sh        # macOS / Linux / Git Bash
scripts\deploy-local.bat       # Windows cmd
```

Open http://localhost:8080 (chat) and http://localhost:8080/admin (token: `dev-admin-token`).
Re-running keeps the database; `--fresh` wipes it too.

**No API key needed.** With `LLM_API_KEY` unset, a built-in mock plays the LLM
deterministically, in English and Turkish, through the same tool loop a real model would use.
For a real LLM, copy `.env.example` to `.env` and set `LLM_API_KEY`, `LLM_BASE_URL`,
`LLM_MODEL` — any OpenAI-compatible endpoint works (model notes in `.env.example`).

Without Docker (Go 1.24+, Node 20+, a Postgres):

```sh
cd frontend && npm install && npm run build && cd ..    # builds into internal/web/dist
DATABASE_URL=postgres://... ADMIN_TOKEN=... go run ./cmd/server   # migrations auto-apply
```

Frontend dev loop: `cd frontend && npm run dev` (proxies `/api` to :8080).
Tests: `go test ./...` covers all the decision logic below, rate limiting and the mock.

## Tech choices, briefly

Full decision table: [`docs/plan.md` §2](./docs/plan.md).

- **React + Vite + TS SPA** — a widget and an admin view need no SSR/SEO; Next.js would be
  dead weight.
- **Go, stdlib `net/http`** — the built-in router is enough, and goroutines suit long-lived
  streaming (SSE) connections. Backend deps: pgx, goose, testify only.
- **Postgres for everything** — leads, conversations, KB content in one store; embedded
  migrations auto-apply at startup.
- **Swappable LLM** — one interface, behind it an OpenAI-compatible adapter (with retries)
  or the keyless mock, chosen by config.
- **The server decides, the model proposes.** Everything that must be reliable — when the bot
  knows enough, whether a lead may be created, duplicate detection, blocking made-up price
  claims — is plain Go code, not model judgment.

### Diagrams

**System architecture** — one deployable: React SPA embedded in the Go binary, Postgres
behind it, the LLM behind one interface:

![System architecture](./docs/architecture.jpg)

**Chatbot flow** — answer first, one question per turn, the email gate at the commitment
moment, finalize in one transaction:

![Chatbot flow](./docs/chatbot-flow.jpg)

**Data model** — four identity layers: session (browser) → conversation (thread) → entity
(person) → ticket (immutable snapshot):

![Data model](./docs/er-diagram.jpg)

### Why Vercel (one Go container)

The whole app is one Go binary embedding the built React app, serving API + static files from
a single origin (no CORS). It deploys as a container (`Dockerfile.vercel`): git-push deploys,
per-PR preview URLs, Neon Postgres via the Marketplace. Active-CPU pricing fits an idle-heavy
widget, and the same Dockerfile runs on Render, Fly or `docker run` — no lock-in. Accepted
trade-offs: cold starts on the Hobby tier (seconds for a static Go binary, plus a
`/api/health` pinger) and SSE counting toward the function time cap (fine — one chat turn per
stream).

## What shipped, and what's next

**Everything the PRD asks for, shipped in the 6h window:** the full chat-to-lead pipeline
(capturing visitor details, an explicit email-confirmation step, duplicate-safe lead
creation, deterministic scoring), an LLM-written summary + suggested reply per lead, the
admin view (search, filters, sorting, transcript drawer, status workflow), English +
Turkish, the keyless mock, and security hardening (required admin token, rate limiting,
conversation caps, hashed IPs, distroless image).

**Also shipped in the same window, beyond the PRD's scope:** the Vercel deployment above;
full-text KB search with typo/paraphrase fallback, tuned against a labeled test set;
returning-visitor recognition ("here are your open requests"); admin extras (server-side
filters, a stats funnel, contact history, OpenAPI docs at `/api/docs`); deeper tests
(frontend unit tests, a Go integration suite against a real Postgres, Playwright E2E).

**Future work, in priority order:** email magic-link verification (today an unverified email
can attach a conversation to an existing ticket — verification makes that merge safe);
vector-search RAG once the KB outgrows full-text search; CAPTCHA (Turnstile) as the next
anti-abuse step.

## How I read the PRD's open questions

**What does the bot ask, and when does it stop?**
It answers first, then asks at most one question per turn, only about what it doesn't know
yet: why they're reaching out, company, company size, timing, name. Intent (pricing / demo /
integration / support / …) is inferred, never asked. Email is the only required field,
requested at the moment of commitment rather than at the door — though after 3 answered
questions the bot asks for it before continuing, so anonymous visitors can't run up LLM
costs. **"Enough to submit" is a fixed server-side rule, not the model's feeling:** the lead
may be created once the bot knows the intent plus either the visitor's problem, one
qualifying detail, or an explicit "I'd rather not say". Hard stops: "just submit", 12 visitor
turns, or a question declined twice. Before submitting, the bot recaps and asks if anything's
missing.

**Tone and personality?**
The bot is "Nex": warm, competent, concise, never pushy, at most one emoji per conversation.
It never invents product facts — any price or product claim must come from a knowledge-base
lookup, backed by a regex guard that blocks unbacked price claims. English and Turkish,
auto-detected with a manual toggle.

**How does sales tell a good lead from a bad one?**
A deterministic score computed in Go, shown with its reasons in the admin drawer: reachability
30 pts (work email beats free mail; disposable domains mean junk), intent 25, company fit 20
(unknown scores zero, never guessed), urgency 15, completeness 10. Hot ≥ 70, Warm ≥ 45,
otherwise Cold; obvious spam is tagged Junk and hidden, not deleted.

**What should the admin view show?**
The team's real question is "who reached out today and why", so that's the default view:
today's requests (Europe/Istanbul), sorted by score, with tier badges, intent chips and a
one-line summary. Stat tiles, search, filters, sortable columns; a drawer shows the score
breakdown, full transcript and a status workflow (new → in review → closed). Junk is hidden
by default; the table becomes cards on phones.

**Spam, empty requests, bot traffic?**
Cheapest defenses first, none of which block a real visitor: spoof-resistant per-IP rate
limiting, a 4 KB message cap, the pre-email question cap, a 40-turn conversation cap,
disposable-domain and honeypot checks at the email step, and a spam score that tags leads
Junk instead of dropping them. IPs are stored hashed. Support requests never create sales
tickets — the bot shares the support channel instead.

**What if the visitor refuses to answer?**
Every question except email can be declined: the bot says "no problem", never asks again, and
the score simply has less signal. Declining the email means no ticket is ever created — the
bot keeps answering, and the drop is logged. A plain email + message form appears only if the
LLM or the stream fails, so an outage never loses a lead.

## Time log

_**Total:** X h Y m — fill in before submitting (hard 6h limit; later commits are out of
evaluation scope)._

---

<a id="turkce"></a>

# NextReach · Web Chatbot İletişim Ajanı (Türkçe)

"Contact Sales" formunun yerine geçen bir landing-page chatbot'u. Önce ziyaretçinin sorusunu
yanıtlıyor, kim olduğunu ve neden yazdığını öğreniyor, konuşmayı puanlanmış ve satışa hazır
bir lead'e dönüştürüyor. Küçük bir admin ekranı da ekibin günün taleplerini hızla gözden
geçirmesini sağlıyor.

**Canlı demo:** https://nextreach-case.vercel.app · **API dokümantasyonu:** https://nextreach-case.vercel.app/api/docs
· **Tasarım dokümanları:** [`docs/plan.md`](./docs/plan.md) + [`docs/`](./docs/) içindeki diyagramlar

## Lokalde çalıştırma

Docker Desktop varsa tek komut yeter (imajı derler, Postgres 16 + uygulamayı başlatır):

```sh
scripts/deploy-local.sh        # macOS / Linux / Git Bash
scripts\deploy-local.bat       # Windows cmd
```

Ardından http://localhost:8080 (sohbet) ve http://localhost:8080/admin (token:
`dev-admin-token`) adreslerini açın. Komutu tekrar çalıştırmak veritabanını korur; `--fresh`
veritabanını da sıfırlar.

**API anahtarı şart değil.** `LLM_API_KEY` tanımlı değilse, LLM'in yerine deterministik bir
mock geçer — gerçek bir modelin izleyeceği araç döngüsünün aynısını Türkçe ve İngilizce
yürütür. Gerçek bir LLM için `.env.example` dosyasını `.env` olarak kopyalayıp `LLM_API_KEY`,
`LLM_BASE_URL` ve `LLM_MODEL` değerlerini doldurun; OpenAI uyumlu her uç nokta çalışır (model
önerileri `.env.example` içinde).

Docker olmadan (Go 1.24+, Node 20+ ve bir Postgres gerekir):

```sh
cd frontend && npm install && npm run build && cd ..    # çıktı internal/web/dist'e gider
DATABASE_URL=postgres://... ADMIN_TOKEN=... go run ./cmd/server   # migration'lar otomatik uygulanır
```

Frontend geliştirme: `cd frontend && npm run dev` (`/api` isteklerini :8080'e yönlendirir).
Testler: `go test ./...` — aşağıda anlatılan karar mantığını, rate limiting'i ve mock'u kapsar.

## Teknoloji seçimleri, kısaca

Kararların tam tablosu [`docs/plan.md` §2](./docs/plan.md) içinde.

- **React + Vite + TS SPA** — widget ve admin ekranı için SSR'a da SEO'ya da gerek yok;
  Next.js fazlalık olurdu.
- **Go, standart kütüphane `net/http`** — Go'nun kendi router'ı yeterli; goroutine modeli
  uzun süre açık kalan SSE (streaming) bağlantılarına çok uygun. Backend bağımlılıkları
  yalnızca pgx, goose, testify.
- **Her şey Postgres'te** — lead'ler, konuşmalar, bilgi bankası tek yerde; migration'lar
  binary'ye gömülü, açılışta kendiliğinden uygulanıyor.
- **Değiştirilebilir LLM** — tek arayüz; arkasında konfigürasyona göre OpenAI uyumlu bir
  adaptör (retry destekli) ya da anahtarsız mock.
- **Karar sunucuda, öneri modelde.** Güvenilir olması gereken her şey — botun "yeterince
  öğrendim" demesi, lead'in oluşturulup oluşturulamayacağı, mükerrer kayıt kontrolü, uydurma
  fiyat iddialarının engellenmesi — modelin insafına bırakılmamış, düz Go kodu.

### Diyagramlar

**Sistem mimarisi** — tek deploy birimi: Go binary'sine gömülü React SPA, arkasında
Postgres, tek arayüzün arkasında LLM:

![Sistem mimarisi](./docs/architecture.jpg)

**Chatbot akışı** — önce yanıt, tur başına tek soru, taahhüt anında e-posta kapısı, tek
transaction'da finalize:

![Chatbot akışı](./docs/chatbot-flow.jpg)

**Veri modeli** — dört kimlik katmanı: oturum (tarayıcı) → konuşma (thread) → entity (kişi)
→ ticket (değişmez anlık görüntü):

![Veri modeli](./docs/er-diagram.jpg)

### Neden Vercel (tek Go container'ı)

Uygulamanın tamamı, derlenmiş React'i içine gömüp API'yi ve statik dosyaları tek origin'den
sunan (CORS derdi yok) tek bir Go binary'si. `Dockerfile.vercel` ile container olarak deploy
ediliyor: git push ile yayın, her PR'a önizleme URL'i, Marketplace üzerinden Neon Postgres.
Aktif-CPU fiyatlandırması çoğu zaman boşta duran bir widget'a iyi oturuyor; aynı Dockerfile
Render'da, Fly'da veya lokalde `docker run` ile de çalıştığı için platforma bağımlılık yok.
Bilinen ödünler: Hobby katmanında soğuk başlangıç (statik Go binary ile saniyeler; `/api/health`
ping'i de yardımcı) ve SSE süresinin fonksiyon sınırına sayılması (sorun değil — her akış tek
sohbet turu).

## Neler teslim edildi, sırada ne var

**PRD'nin istediği her şey, 6 saatlik sürede:** sohbetten lead'e uçtan uca akış (ziyaretçi
bilgilerinin toplanması, açık onaylı e-posta adımı, mükerrer kaydı önleyen lead oluşturma,
deterministik puanlama), her lead için LLM'in yazdığı özet + önerilen yanıt, admin ekranı
(arama, filtreler, sıralama, konuşma dökümü, durum akışı), Türkçe + İngilizce, anahtarsız
mock ve güvenlik önlemleri (zorunlu admin token, rate limiting, konuşma sınırları,
hash'lenmiş IP'ler, distroless imaj).

**Aynı sürede, PRD kapsamının ötesinde teslim edilenler:** yukarıdaki Vercel dağıtımı; yazım
hatalarını ve farklı ifadeleri de yakalayan, etiketli bir test setiyle ayarlanmış tam metin
bilgi bankası araması; geri dönen ziyaretçiyi tanıma ("açık talepleriniz şunlar"); admin
ekstraları (sunucu tarafı filtreler, istatistik funnel'ı, kişi geçmişi, `/api/docs` adresinde
OpenAPI dokümantasyonu); daha derin testler (frontend birim testleri, gerçek Postgres'e karşı
Go entegrasyon paketi, Playwright E2E).

**Gelecek çalışmalar, öncelik sırasıyla:** e-posta magic-link doğrulaması (bugün doğrulanmamış
bir e-posta mevcut bir talebe konuşma ekleyebiliyor — doğrulama bunu güvenli kılar); bilgi
bankası tam metin aramayı aştığında vektör aramalı RAG; bir sonraki anti-spam basamağı olarak
CAPTCHA (Turnstile).

## PRD'nin açık bıraktığı soruları nasıl yorumladım

**Bot neyi soruyor, ne zaman duruyor?**
Önce ziyaretçinin sorusunu yanıtlıyor; sonra tur başına en fazla bir soru soruyor, yalnızca
henüz bilmediklerini: neden yazdığı, şirketi, şirket büyüklüğü, zamanlama, isim. Niyet
(fiyat / demo / entegrasyon / destek / …) konuşmadan çıkarılıyor, asla sorulmuyor. Tek zorunlu
alan e-posta; kapıda değil, ziyaretçinin gerçekten ilgilendiği anlaşıldığında isteniyor —
yine de 3 yanıtlanmış sorudan sonra bot devam etmeden önce e-postayı istiyor ki anonim
ziyaretçiler LLM maliyetini şişiremesin. **"Artık göndermeye yeter" kararı modelin hissiyatı
değil, sunucudaki sabit bir kural:** bot niyeti ve buna ek olarak ziyaretçinin derdini, bir
niteleyici bilgiyi ya da açık bir "söylemek istemiyorum"u öğrendiğinde lead oluşturulabiliyor.
Kesin duraklar: "gönder yeter", 12 ziyaretçi turu, aynı sorunun iki kez geri çevrilmesi.
Göndermeden önce bot özet geçip eklemek istediği bir şey olup olmadığını soruyor.

**Botun tonu ve kişiliği?**
Botun adı "Nex": samimi, işini bilen, kısa konuşan, asla ısrarcı olmayan; konuşma başına en
fazla bir emoji. Ürün bilgisi uydurmuyor — her fiyat veya ürün iddiası bilgi bankası
aramasından gelmek zorunda; gelmemişse deterministik bir regex denetimi fiyat iddiasını
engelliyor. Türkçe ve İngilizce (widget dili otomatik algılıyor, elle değiştirilebiliyor).

**Satış ekibi iyi lead'i kötüsünden nasıl ayıracak?**
Go'da hesaplanan deterministik bir puan; gerekçeleriyle birlikte admin detay panelinde
görünüyor: ulaşılabilirlik 30 puan (iş e-postası ücretsiz e-postadan değerli; tek kullanımlık
adresler çöp sayılır), niyet 25, şirket uyumu 20 (bilinmeyen sıfır alır, asla tahmin edilmez),
aciliyet 15, doluluk 10. Hot ≥ 70, Warm ≥ 45, gerisi Cold; bariz spam silinmek yerine Junk
olarak işaretlenip gizleniyor.

**Admin ekranında ne olmalı?**
Ekibin asıl sorusu "bugün kim, neden yazdı" olduğu için varsayılan görünüm bu: günün talepleri
(Europe/Istanbul saatiyle), puana göre sıralı; seviye rozetleri, niyet etiketleri, tek
satırlık özet. İstatistik kutuları, arama, filtreler, sıralanabilir sütunlar; detay panelinde
puanın dökümü, konuşmanın tamamı ve durum akışı (yeni → incelemede → kapandı). Junk varsayılan
olarak gizli; tablo telefonda karta dönüşüyor.

**Spam, boş talepler, bot trafiği?**
Önce en ucuz savunmalar — hiçbiri gerçek bir ziyaretçinin önünü kesmiyor: spoof'a dayanıklı IP
başına rate limiting, 4 KB mesaj sınırı, e-posta öncesi soru sınırı, 40 turluk konuşma sınırı,
e-posta adımında tek kullanımlık alan adı ve honeypot kontrolleri, lead'i silmek yerine Junk
olarak işaretleyen bir spam puanı. IP'ler hash'lenerek saklanıyor. Destek talebi hiçbir zaman
satış kaydı oluşturmuyor — bot destek kanalını paylaşıyor, liste temiz kalıyor.

**Ziyaretçi yanıt vermek istemezse?**
E-posta dışındaki her soru geri çevrilebilir: bot "hiç sorun değil" deyip bir daha sormuyor;
puanlama yalnızca daha az sinyalle çalışıyor. E-postayı geri çevirmek hiçbir zaman kayıt
oluşturmuyor — bot yanıtlamaya devam ediyor, vazgeçme anı loglanıyor. Düz e-posta + mesaj
formu yalnızca LLM veya akış çöktüğünde görünüyor; bir kesinti hiçbir lead'i kaybettirmiyor.

## Süre kaydı

_**Toplam:** X sa Y dk — teslimden önce doldurun (6 saat kesin sınır; belirtilen süreden
sonraki commit'ler değerlendirme dışıdır)._
