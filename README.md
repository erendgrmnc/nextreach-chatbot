# NextReach · Web Chatbot Contact Agent

**English** (below) · **Türkçe** için [aşağı inin](#turkce)

A landing-page chatbot that replaces the "Contact Sales" form: it opens instantly, answers the
visitor's question first, understands *who / why / how urgent*, and produces a sales-ready
lead. A small admin view lets the team triage today's requests.

> Design docs: [`docs/plan.md`](./docs/plan.md) and the diagrams in [`docs/`](./docs/).

**Live demo:** https://nextreach-case.vercel.app · API docs: https://nextreach-case.vercel.app/api/docs

## How to run locally

**One command with Docker Desktop** (builds the image, starts Postgres 16 + the app):

```sh
scripts/deploy-local.sh        # macOS / Linux / Git Bash
scripts\deploy-local.bat       # Windows cmd
```

Then open http://localhost:8080 (chat widget) and http://localhost:8080/admin
(token: `dev-admin-token`, supplied by the script; the server refuses to start without an
`ADMIN_TOKEN`). Re-running replaces the app container and keeps the DB volume; `--fresh`
drops the volume too.

**No API key needed:** with `LLM_API_KEY` unset the server uses a deterministic mock adapter
that walks the real tool loop (`search_kb` → `update_lead` → `finalize_lead`), in English and
Turkish. For a real LLM, copy `.env.example` to `.env` and set `LLM_API_KEY`, `LLM_BASE_URL`
and `LLM_MODEL`. Any OpenAI-compatible endpoint works; pick a model that is reliable at tool
calling (model notes are in `.env.example`).

**Without Docker** (Go 1.24+, Node 20+, a Postgres):

```sh
cd frontend && npm install && npm run build && cd ..    # builds into internal/web/dist
DATABASE_URL=postgres://... ADMIN_TOKEN=... go run ./cmd/server   # migrations auto-apply
```

Frontend dev loop: `cd frontend && npm run dev` (proxies `/api` to :8080).
Tests: `go test ./...` covers the scorer, the ENOUGH rule, merge rules, the dedup gate, the
grounding guard, finalize gates, rate limiting and the mock adapter.

## Tech choices and why

The full decision table is in [`docs/plan.md` §2](./docs/plan.md). Short version:

- **React + Vite + TS SPA.** A widget plus an admin view needs no SSR or SEO, so Next.js
  would be dead weight.
- **Go with stdlib `net/http`.** Go 1.22 `ServeMux` does method + pattern routing, so there is
  no router dependency. Goroutine-per-request suits a long-lived SSE server. Backend deps are
  pgx, goose and testify only.
- **Postgres for everything** (leads, conversations, KB templates). One store, no extra infra;
  goose migrations are embedded and auto-apply at startup.
- **Provider-agnostic LLM interface.** An OpenAI-compatible adapter (with retry and
  Retry-After handling for rate limits) plus a keyless deterministic mock, chosen by config.
- **Conversation state is server-authoritative.** Go owns the ENOUGH rule, the finalize gates,
  the dedup transaction and the grounding backstop; the LLM only proposes.

### Why deploy on Vercel (single Go container)

The whole app is one Go binary that embeds the built React app and serves `/api` plus static
files from a single origin (no CORS). It ships as a container via `Dockerfile.vercel`, which
keeps frontend and backend on one platform with one pipeline: git-push deploys, per-PR preview
URLs, secrets scoped per environment.

- **Cost fits the traffic shape.** Active-CPU pricing bills execution, not wall time, and a
  contact widget is idle-heavy.
- **No lock-in.** The same Dockerfile runs on Render, Fly or `docker run` locally; Vercel is a
  deployment detail, not an architecture commitment.
- **Neon integrates natively** through the Vercel Marketplace, and its database branching
  pairs with preview deployments.
- **Accepted caveats:** SSE time counts toward the function duration cap (fine, one chat turn
  per stream); the Hobby tier cold-starts after idle (a static Go binary keeps that to
  seconds, and a pinger on `/api/health` mitigates it); containers are stateless by design
  since all state lives in Postgres.

## What was cut, and what I would add with more time

Shipped and verified: the full chat-to-lead pipeline (slot capture, email gate with explicit
confirmation, one-transaction finalize with 7-day dedup, deterministic scoring), post-commit
LLM enrichment (rep-facing summary + suggested reply per ticket, degrading to `needs_review`
on failure), the admin roster (search, filters, sorting, drawer with transcript modal, status
workflow), EN/TR support, the keyless mock, security hardening (required admin token,
constant-time auth, trusted-proxy rate limiting, conversation caps, security headers, nonroot
distroless image).

Deliberately out of the 6h clock — and since delivered in the out-of-clock roadmap phase
(commit history shows the boundary):

- **Vercel deployment** — live at the URL above (Dockerfile container + Neon via the
  Vercel Marketplace).
- **Full-text KB search** — language-aware `tsvector` over 50 chunks from `docs/kb`, rank
  abstention, `pg_trgm` paraphrase/typo fallback, threshold pinned against a labeled
  should-answer/should-abstain set.
- **`get_my_tickets`** + returning-visitor greeting (coarse status only; identity resolved
  server-side, pre-filled for returning visitors).
- **Admin extras** — server-side intent/status/search filters, `/api/admin/stats` funnel,
  entity contact history; **funnel events**; **Idempotency-Key** on the fallback finalize;
  **OpenAPI docs** at `/api/docs`.
- **Test depth** — Vitest+RTL unit tests, a Go integration suite (finalize race, email
  collision, SSE, KB labeled set) against an ephemeral Postgres, Playwright E2E.

Still open, in rough priority order:

- **Email magic-link verification**, which also unlocks safer identity merging (today an
  unverified email can attach a conversation to an existing ticket).
- **pgvector hybrid RAG** once the KB outgrows a few hundred documents or paraphrase misses
  show up in abstention logs; embedding-based dedup after that.
- **Turnstile** (CAPTCHA) as the next anti-abuse rung, plus HMAC for IP hashes and a forced
  Secure cookie flag in production config.

## How I interpreted the PRD's open questions

**What does the bot ask, in what order, and when does it stop?**
It answers the visitor's question first, then asks at most one question per turn, only for
empty slots: the reason they reached out ("problem"), company, company size, timing, name.
Intent (pricing / demo / integration / support / partnership / other) is inferred, never
asked. Email is the single required field and is requested at the commitment moment, not at
the door; after at most 3 answered questions the bot must ask for it before answering more
(bounds anonymous LLM spend). "Enough" is a deterministic Go rule, not a model feeling:
intent + (problem or one qualifier or an explicit decline) + at least one turn. Hard stops:
"just submit", 12 visitor turns, or a slot declined twice. Before submitting, the bot recaps
and asks whether the visitor wants to add anything; handing over an email is not treated as
confirmation.

**Tone and personality?**
The bot is "Nex": warm, competent, concise, never pushy, at most one emoji per conversation.
It answers first and asks second. It never invents product facts: any pricing or product
claim must come from a KB lookup, backed by a deterministic regex guard that blocks ungrounded
price claims. It speaks English and Turkish (the widget auto-detects and the visitor can
toggle).

**How does sales tell a good lead from a bad one?**
A deterministic score in Go, visible with its reasons in the admin drawer: reachability 30
(work email beats free mail; disposable domains are junk), intent 25, ICP fit 20 (company,
size, e-commerce; unknown scores zero, never guessed), urgency 15, completeness 10. Tiers:
Hot ≥ 70, Warm ≥ 45, Cold below, and a Junk override that hides (not deletes) spam.

**What should the admin view show?**
The question the team actually asks is "who reached out today and why", so the default view is
today's requests (Europe/Istanbul), sorted by score, with tier badges, intent chips and a
one-line summary. Stat tiles (total / Hot / Warm / Cold), free-text search, tier, intent and
status filters, sortable columns, and a detail drawer with the "why", the score breakdown,
the full transcript and a status workflow (new → in review → closed). Junk is hidden by
default. The table becomes cards on phones.

**Spam, empty requests, bot traffic?**
Cheapest defenses first, and none of them hard-block a real visitor: per-IP rate limiting
(spoof-resistant: X-Forwarded-For is honored only behind a declared trusted proxy), a 4 KB
message cap, the pre-email question cap, a 40-turn conversation cap, disposable-domain and
honeypot checks at the email slot, and a spam score at finalize that tags leads as Junk
rather than dropping them. IPs are stored hashed. A support request never creates a sales
ticket at all: the bot shares the support channel and keeps the roster clean.

**What if the visitor refuses to answer?**
Every slot except email is decline-tolerant: the bot says "no problem", records the decline,
never asks again, and the scorer simply gets less signal. Declining the email means no ticket
is created, ever; the bot keeps answering questions and the drop is a funnel event. The plain
email + message form appears only when the LLM or the stream fails, so a lead is never lost
to an outage.

## Time log

_**Total time:** X h Y m — fill in before submitting (hard 6h limit; commits after the stated
time are out of evaluation scope)._

---

<a id="turkce"></a>

# NextReach · Web Chatbot İletişim Agent'ı (Türkçe)

"Contact Sales" formunun yerini alan bir landing-page chatbot'u: anında açılır, önce
ziyaretçinin sorusunu yanıtlar, *kim / neden / ne kadar acil* bilgisini anlar ve satış
ekibinin harekete geçebileceği bir talep üretir. Küçük bir admin görünümü ekibin günün
taleplerini önceliklendirmesini sağlar.

> Tasarım dokümanları: [`docs/plan.md`](./docs/plan.md) ve [`docs/`](./docs/) içindeki
> diyagramlar.

**Canlı demo:** https://nextreach-case.vercel.app · API dokümanı: https://nextreach-case.vercel.app/api/docs

## Lokalde çalıştırma

**Docker Desktop ile tek komut** (imajı derler, Postgres 16 + uygulamayı başlatır):

```sh
scripts/deploy-local.sh        # macOS / Linux / Git Bash
scripts\deploy-local.bat       # Windows cmd
```

Sonra http://localhost:8080 (sohbet widget'ı) ve http://localhost:8080/admin adreslerini açın
(token: `dev-admin-token`, script sağlar; sunucu `ADMIN_TOKEN` olmadan başlamaz). Script'i
yeniden çalıştırmak uygulama container'ını değiştirir, veritabanı volume'unu korur; `--fresh`
volume'u da siler.

**API anahtarı gerekmez:** `LLM_API_KEY` boşken sunucu, gerçek araç döngüsünü (`search_kb` →
`update_lead` → `finalize_lead`) İngilizce ve Türkçe yürüten deterministik bir mock adaptör
kullanır. Gerçek bir LLM için `.env.example` dosyasını `.env` olarak kopyalayıp `LLM_API_KEY`,
`LLM_BASE_URL` ve `LLM_MODEL` değerlerini girin. OpenAI uyumlu her uç nokta çalışır; araç
çağrılarında güvenilir bir model seçin (model notları `.env.example` içinde).

**Docker'sız** (Go 1.24+, Node 20+, bir Postgres):

```sh
cd frontend && npm install && npm run build && cd ..    # internal/web/dist içine derler
DATABASE_URL=postgres://... ADMIN_TOKEN=... go run ./cmd/server   # migration'lar otomatik
```

Frontend geliştirme: `cd frontend && npm run dev` (`/api`'yi :8080'e proxy'ler).
Testler: `go test ./...` puanlayıcıyı, ENOUGH kuralını, birleştirme kurallarını, dedup
kapısını, grounding korumasını, finalize kapılarını, rate limiting'i ve mock adaptörü kapsar.

## Teknoloji seçimleri ve gerekçeleri

Tam karar tablosu [`docs/plan.md` §2](./docs/plan.md) içinde. Kısaca:

- **React + Vite + TS SPA.** Widget + admin görünümü için SSR veya SEO gerekmez; Next.js
  gereksiz yük olurdu.
- **Go, stdlib `net/http`.** Go 1.22 `ServeMux` metot + desen yönlendirmesi yapar, router
  bağımlılığı yoktur. İstek başına goroutine, uzun ömürlü bir SSE sunucusuna uyar. Backend
  bağımlılıkları yalnızca pgx, goose ve testify.
- **Her şey için Postgres** (talepler, konuşmalar, KB şablonları). Tek depo, ek altyapı yok;
  goose migration'ları gömülüdür ve açılışta otomatik uygulanır.
- **Sağlayıcı bağımsız LLM arayüzü.** OpenAI uyumlu adaptör (rate limit için retry ve
  Retry-After desteğiyle) + anahtarsız deterministik mock; seçim konfigürasyonla yapılır.
- **Konuşma durumu sunucu otoritesindedir.** ENOUGH kuralı, finalize kapıları, dedup
  transaction'ı ve grounding denetimi Go'dadır; LLM yalnızca önerir.

### Neden Vercel (tek Go container'ı)

Uygulamanın tamamı, derlenmiş React'i gömen ve `/api` + statik dosyaları tek origin'den (CORS
yok) sunan tek bir Go binary'sidir. `Dockerfile.vercel` ile container olarak dağıtılır:
frontend ve backend tek platformda, tek pipeline'da; git-push ile deploy, PR başına önizleme
URL'i, ortam başına secret yönetimi.

- **Maliyet trafiğe uyar.** Aktif-CPU fiyatlandırması duvar süresini değil çalışmayı
  faturalandırır; iletişim widget'ı çoğunlukla boştadır.
- **Kilitlenme yok.** Aynı Dockerfile Render'da, Fly'da veya lokalde `docker run` ile çalışır.
- **Neon, Vercel Marketplace üzerinden entegre olur**; veritabanı dallanması önizleme
  deploy'larıyla eşleşir.
- **Kabul edilen ödünler:** SSE süresi fonksiyon süre sınırına sayılır (sorun değil; her akış
  tek sohbet turudur); Hobby katmanı boşta kaldıktan sonra soğuk başlar (statik Go binary
  bunu saniyelere indirir, `/api/health` pinger'ı hafifletir); container'lar tasarım gereği
  durumsuzdur, tüm durum Postgres'tedir.

## 6 saatte yapamadıklarım, daha fazla zamanla eklerdim

Tamamlanan ve doğrulanan: sohbetten talebe uçtan uca hat (slot yakalama, açık onaylı e-posta
kapısı, 7 günlük dedup'lı tek-transaction finalize, deterministik puanlama), commit sonrası
LLM zenginleştirme (bilet başına satışçıya dönük özet + önerilen yanıt; hata durumunda
`needs_review` olarak düşer), admin roster'ı (arama, filtreler, sıralama, konuşma dökümü
modallı detay çekmecesi, durum akışı), EN/TR desteği, anahtarsız mock, güvenlik
sıkılaştırması (zorunlu admin token, sabit-zamanlı doğrulama, güvenilir-proxy'ye duyarlı rate
limiting, konuşma sınırları, güvenlik başlıkları, nonroot distroless imaj).

Bilinçli olarak 6 saatlik sürenin dışında bırakılanlar — ve sonrasında saat dışı yol haritası
aşamasında teslim edilenler (sınır commit geçmişinde görünür):

- **Vercel dağıtımı** — yukarıdaki adreste canlı (Dockerfile container'ı + Vercel
  Marketplace üzerinden Neon).
- **Tam metin KB araması** — `docs/kb` içeriğinden 50 parça üzerinde dile duyarlı
  `tsvector`, rank eşiğiyle abstention, `pg_trgm` paraphrase/yazım hatası yedeği;
  eşik etiketli bir yanıtla/çekimser-kal setiyle sabitlendi.
- **`get_my_tickets`** + geri dönen ziyaretçi karşılaması (yalnızca kaba durum; kimlik
  sunucu tarafında çözülür, geri dönen ziyaretçi için önceden doldurulur).
- **Admin ekstraları** — sunucu tarafı intent/durum/arama filtreleri, `/api/admin/stats`
  funnel'ı, kişi geçmişi; **funnel olayları**; yedek formda **Idempotency-Key**;
  `/api/docs` adresinde **OpenAPI dokümanı**.
- **Test derinliği** — Vitest+RTL birim testleri, geçici Postgres'e karşı Go entegrasyon
  paketi (finalize yarışı, e-posta çakışması, SSE, etiketli KB seti), Playwright E2E.

Hâlâ açık olanlar, kabaca öncelik sırasıyla:

- **E-posta magic-link doğrulaması**; bugün doğrulanmamış bir e-posta mevcut bir bilete
  konuşma ekleyebiliyor, doğrulama bunu da güvenli kılar.
- **pgvector hibrit RAG**, KB birkaç yüz dokümanı aştığında veya abstention loglarında
  paraphrase kaçakları görüldüğünde; sonrasında embedding tabanlı dedup.
- **Turnstile** (CAPTCHA) bir sonraki anti-abuse basamağı; ayrıca IP hash'leri için HMAC ve
  üretimde zorunlu Secure çerez bayrağı.

## PRD'nin açık bıraktığı soruları nasıl yorumladım

**Bot neyi, hangi sırayla soracak; ne zaman "yeter" diyecek?**
Önce ziyaretçinin sorusunu yanıtlar, sonra tur başına en fazla bir soru sorar ve yalnızca boş
slotlar için: ulaşma nedeni ("problem"), şirket, şirket büyüklüğü, zamanlama, isim. Intent
(pricing / demo / integration / support / partnership / other) çıkarımla bulunur, asla
sorulmaz. E-posta tek zorunlu alandır ve kapıda değil taahhüt anında istenir; en fazla 3
yanıtlanmış sorudan sonra bot devam etmeden önce e-postayı istemek zorundadır (anonim LLM
harcamasını sınırlar). "Yeter" modelin hissi değil deterministik bir Go kuralıdır: intent +
(problem veya bir niteleyici veya açık bir ret) + en az bir tur. Sert duraklar: "gönder
yeter", 12 ziyaretçi turu veya iki kez reddedilen slot. Göndermeden önce bot özetler ve
eklemek istediği bir şey olup olmadığını sorar; e-posta vermek onay sayılmaz.

**Botun tonu ve kişiliği?**
Bot "Nex": sıcak, yetkin, öz; asla ısrarcı değil; konuşma başına en fazla bir emoji. Önce
yanıtlar, sonra sorar. Ürün bilgisi uydurmaz: her fiyat/ürün iddiası KB aramasından gelmek
zorundadır ve temelsiz fiyat iddialarını engelleyen deterministik bir regex denetimiyle
desteklenir. İngilizce ve Türkçe konuşur (widget otomatik algılar, ziyaretçi değiştirebilir).

**Satış ekibi iyi lead'i kötüsünden nasıl ayırt edecek?**
Go'da deterministik bir puan; gerekçeleriyle birlikte admin çekmecesinde görünür:
ulaşılabilirlik 30 (iş e-postası ücretsiz e-postadan iyidir; tek kullanımlık alanlar junk),
intent 25, ICP uyumu 20 (şirket, büyüklük, e-ticaret; bilinmeyen sıfırdır, asla tahmin
edilmez), aciliyet 15, doluluk 10. Seviyeler: Hot ≥ 70, Warm ≥ 45, altı Cold; spam'i silmeyip
gizleyen bir Junk kuralı vardır.

**Admin görünümünde ne gösterilmeli?**
Ekibin gerçek sorusu "bugün kim, neden ulaştı" olduğundan varsayılan görünüm günün talepleri
(Europe/Istanbul), puana göre sıralı; seviye rozetleri, intent etiketleri ve tek satırlık
özetle. İstatistik kutuları (toplam / Hot / Warm / Cold), serbest metin arama, seviye, intent
ve durum filtreleri, sıralanabilir sütunlar; detay çekmecesinde "neden", puan dökümü, tam
konuşma dökümü ve durum akışı (yeni → incelemede → kapandı). Junk varsayılan olarak gizlidir.
Tablo telefonlarda karta dönüşür.

**Spam, boş talepler, bot trafiği?**
Önce en ucuz savunmalar ve hiçbiri gerçek bir ziyaretçiyi tamamen engellemez: IP başına rate
limiting (spoof'a dayanıklı: X-Forwarded-For yalnızca tanımlı güvenilir proxy arkasında
dikkate alınır), 4 KB mesaj sınırı, e-posta öncesi soru sınırı, 40 turluk konuşma sınırı,
e-posta slotunda tek kullanımlık alan ve honeypot kontrolleri, finalize'da talebi silmek
yerine Junk olarak etiketleyen spam puanı. IP'ler hash'lenerek saklanır. Destek talebi hiçbir
zaman satış bileti oluşturmaz: bot destek kanalını paylaşır, roster temiz kalır.

**Ziyaretçi bir soruyu yanıtlamak istemezse?**
E-posta dışındaki her slot reddedilebilir: bot "hiç sorun değil" der, reddi kaydeder, bir daha
sormaz; puanlayıcı yalnızca daha az sinyal alır. E-postayı reddetmek hiçbir zaman bilet
oluşturmaz; bot soruları yanıtlamaya devam eder ve düşüş bir funnel olayı olarak kaydedilir.
Düz e-posta + mesaj formu yalnızca LLM veya akış hatasında görünür; kesinti bir lead
kaybettirmez.

## Süre kaydı

_**Toplam süre:** X sa Y dk — teslimden önce doldurun (6 saat kesin sınır; belirtilen süreden
sonraki commit'ler değerlendirme kapsamı dışındadır)._
