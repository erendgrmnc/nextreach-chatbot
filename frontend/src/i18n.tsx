// Hand-rolled i18n: typed keys, EN/TR dictionaries, a context hook and a
// toggle. Choice persists in localStorage; first visit auto-detects from the
// browser language.
import { createContext, ReactNode, useContext, useState } from "react";


export type Language = "en" | "tr";

const LANGUAGE_STORAGE_KEY = "nextreach.language";

const dictionaries = {
  en: {
    // Landing
    heroKicker: "Analytics for e-commerce teams",
    heroTitleLead: "Know",
    heroTitleWhy: "why",
    heroTitleRest: "your store",
    heroTitleTail: "sells, not just how much.",
    heroCopy:
      "Revenue, funnel, cohort and product analytics in one warm, readable dashboard. Built for mid-size e-commerce firms that outgrew spreadsheets.",
    contactUs: "Contact Us",
    heroCTA: "Talk to us. It's a chat, not a form",
    ctaSecondary: "See plans",
    metricRepeat: "avg. uplift in repeat purchases",
    metricInstall: "from install to first insight",
    metricStores: "mid-size stores on NextReach",
    stripLabel: "Trusted by growing storefronts",
    vizTitle: "Atelier Mode · Growth",
    vizRevenue: "Revenue · 30 days",
    vizConversion: "Conversion",
    vizRepeat: "Repeat rate",
    vizToastTitle: "Hot lead from chat",
    vizToastSub: "pricing · replies in 4h",
    featuresKicker: "What you get",
    featuresTitle: "The why behind every number.",
    feature1Title: "Funnel & cohort clarity",
    feature1Copy:
      "Follow a visitor from first click to repeat purchase and see where revenue leaks, and why.",
    feature2Title: "Plugged in, in minutes",
    feature2Copy:
      "Native Shopify and WooCommerce integrations connect most stores in under 15 minutes, without filing an engineering ticket.",
    feature3Title: "Answers, not exports",
    feature3Copy:
      "Revenue, product and campaign analytics in one readable dashboard, instead of another CSV to wrangle.",
    quoteText:
      "NextReach showed us why our best-selling line was quietly bleeding margin. We fixed it in a week.",
    quoteAuthor: "Derya K. · Head of Growth, Atelier Mode",
    pricingKicker: "Plans",
    pricingTitle: "Simple plans that grow with you",
    pricingNote: "Annual billing saves 20% · every plan starts with a 14-day free trial",
    planPerMonth: "/mo",
    planPopular: "Most chosen",
    planCTA: "Chat about this plan",
    planStarterTag: "For a first storefront",
    planStarterFeatures: "1 storefront|Core dashboards|14-day free trial",
    planGrowthTag: "For growing brands",
    planGrowthFeatures:
      "Up to 5 storefronts|Funnel + cohort analytics|Shopify & WooCommerce built in",
    planScaleTag: "For multi-store operations",
    planScaleFeatures: "Unlimited storefronts|REST API + CSV import|Dedicated support · 4h response",
    finalTitle: "Ready to know why?",
    finalCopy:
      "Nex, our assistant, answers pricing and product questions right here, and hands you to a human when it matters.",
    footerNote: "case study build",
    teamView: "Team view",
    // Widget
    widgetSubtitle: "NextReach assistant",
    greeting:
      "Hi, I'm Nex 👋 Ask me anything about NextReach: pricing, integrations, or how we'd fit your store. What brings you by?",
    greetingReturning:
      "Welcome back 👋 I can see you have an open request with our team. Want an update on it, or is this about something new?",
    composerPlaceholder: "Ask about pricing, integrations…",
    send: "Send",
    toolSearching: "Checking our docs…",
    toolFinalizing: "Sending to the team…",
    toolFinalized: "Request sent, wrapping things up…",
    toolWorking: "Working on it…",
    fallbackIntro:
      "The assistant hit a snag. Leave your details and the team will get back to you directly.",
    fallbackEmail: "Work email",
    fallbackMessage: "What can we help with?",
    fallbackSubmit: "Send to the team",
    doneMessage: "Your request is with our team. They'll reach out shortly.",
    newChat: "Start a new conversation",
    ticketRef: "Ref:",
    closeChat: "Close chat",
    openChat: "Open chat",
    // Admin
    adminTitle: "Requests",
    adminSubtitle: "Scored by reachability, intent, fit and urgency · Europe/Istanbul",
    adminLoginTitle: "Team view",
    adminLoginHint: "Enter the team access token (stub bearer auth for the case study).",
    adminTokenPlaceholder: "Access token",
    adminEnter: "Enter",
    adminTokenInvalid: "That token was rejected. Enter a valid access token.",
    adminLogout: "Sign out",
    searchPlaceholder: "Search name, company, email, summary…",
    allTiers: "All",
    allIntents: "All intents",
    allStatuses: "All statuses",
    todayOnly: "Today only",
    refresh: "Refresh",
    statTotal: "requests",
    statJunkHidden: "junk hidden",
    funnelTitle: "Today's funnel",
    funnelSessions: "sessions",
    funnelEngaged: "engaged",
    funnelEmail: "email captured",
    funnelFinalized: "submitted",
    funnelDeclined: "email declined",
    funnelFallback: "fallback form",
    funnelLockdown: "lockdowns",
    drawerHistory: "Previous requests",
    colSubmitted: "Submitted",
    colName: "Name",
    colCompany: "Company",
    colIntent: "Intent",
    colUrgency: "Urgency",
    colTier: "Tier",
    colScore: "Score",
    colEmail: "Email",
    colStatus: "Status",
    colSummary: "Summary",
    status_new: "New",
    status_in_review: "In review",
    status_closed: "Closed",
    emptyLeads: "No requests match this view yet.",
    emptyHint: "New conversations from the landing page land here, scored and deduped.",
    drawerWhy: "Why they reached out",
    drawerTier: "Tier / score",
    drawerStatus: "Status",
    drawerReasons: "Score reasons",
    drawerReply: "Suggested reply",
    copyReply: "Copy",
    enrichPending: "AI notes are on their way; refresh in a few seconds.",
    enrichFailed: "AI notes failed for this ticket; read the transcript below.",
    drawerTranscript: "Transcript",
    viewTranscript: "View chat history",
    close: "Close",
  },
  tr: {
    // Landing
    heroKicker: "E-ticaret ekipleri için analitik",
    heroTitleLead: "Mağazanızın",
    heroTitleWhy: "neden",
    heroTitleRest: "sattığını bilin,",
    heroTitleTail: "sadece ne kadar sattığını değil.",
    heroCopy:
      "Gelir, funnel, kohort ve ürün analitiği tek bir sıcak, okunabilir dashboard'da. Excel'i aşmış orta ölçekli e-ticaret firmaları için tasarlandı.",
    contactUs: "Bize Ulaşın",
    heroCTA: "Bizimle konuşun. Form değil, sohbet",
    ctaSecondary: "Planları görün",
    metricRepeat: "tekrar satın almada ort. artış",
    metricInstall: "kurulumdan ilk içgörüye",
    metricStores: "NextReach kullanan orta ölçekli mağaza",
    stripLabel: "Büyüyen mağazaların tercihi",
    vizTitle: "Atelier Mode · Growth",
    vizRevenue: "Gelir · 30 gün",
    vizConversion: "Dönüşüm",
    vizRepeat: "Tekrar oranı",
    vizToastTitle: "Sohbetten sıcak lead",
    vizToastSub: "fiyatlandırma · 4s içinde yanıt",
    featuresKicker: "Neler sunuyoruz",
    featuresTitle: "Her sayının arkasındaki neden.",
    feature1Title: "Funnel ve kohort netliği",
    feature1Copy:
      "Ziyaretçiyi ilk tıklamadan tekrar satın almaya kadar izleyin; gelirin nerede ve neden sızdığını görün.",
    feature2Title: "Dakikalar içinde bağlı",
    feature2Copy:
      "Yerleşik Shopify ve WooCommerce entegrasyonları çoğu mağazayı 15 dakikadan kısa sürede bağlar. Mühendislik talebi gerekmez.",
    feature3Title: "Rapor değil, cevap",
    feature3Copy:
      "Gelir, ürün ve kampanya analitiği tek okunabilir panoda, bir CSV yığını daha değil.",
    quoteText:
      "NextReach, en çok satan serimizin sessizce kâr kaybettirdiğini gösterdi. Bir haftada düzelttik.",
    quoteAuthor: "Derya K. · Büyüme Direktörü, Atelier Mode",
    pricingKicker: "Planlar",
    pricingTitle: "Sizinle büyüyen sade planlar",
    pricingNote: "Yıllık ödemede %20 indirim · her plan 14 günlük ücretsiz deneme ile başlar",
    planPerMonth: "/ay",
    planPopular: "En çok tercih edilen",
    planCTA: "Bu planı konuşalım",
    planStarterTag: "İlk mağazanız için",
    planStarterFeatures: "1 mağaza|Temel panolar|14 gün ücretsiz deneme",
    planGrowthTag: "Büyüyen markalar için",
    planGrowthFeatures:
      "5 mağazaya kadar|Funnel + kohort analitiği|Yerleşik Shopify & WooCommerce",
    planScaleTag: "Çoklu mağaza operasyonları için",
    planScaleFeatures: "Sınırsız mağaza|REST API + CSV içe aktarma|Özel destek · 4s yanıt",
    finalTitle: "Nedenini öğrenmeye hazır mısınız?",
    finalCopy:
      "Asistanımız Nex fiyat ve ürün sorularını burada yanıtlar; gerektiğinde sizi bir insana devreder.",
    footerNote: "vaka çalışması",
    teamView: "Ekip görünümü",
    // Widget
    widgetSubtitle: "NextReach asistanı",
    greeting:
      "Merhaba, ben Nex 👋 NextReach hakkında her şeyi sorabilirsiniz: fiyatlar, entegrasyonlar veya mağazanıza nasıl uyacağımız. Sizi buraya getiren nedir?",
    greetingReturning:
      "Tekrar merhaba 👋 Ekibimizde açık bir talebiniz görünüyor. Durumunu mu öğrenmek istersiniz, yoksa yeni bir konu mu var?",
    composerPlaceholder: "Fiyat, entegrasyon… sorun",
    send: "Gönder",
    toolSearching: "Dokümanlarımıza bakıyorum…",
    toolFinalizing: "Ekibe iletiyorum…",
    toolFinalized: "Talebiniz iletildi, tamamlıyorum…",
    toolWorking: "Üzerinde çalışıyorum…",
    fallbackIntro:
      "Asistanda bir sorun oluştu. Bilgilerinizi bırakın, ekibimiz size doğrudan dönüş yapsın.",
    fallbackEmail: "İş e-postası",
    fallbackMessage: "Size nasıl yardımcı olabiliriz?",
    fallbackSubmit: "Ekibe gönder",
    doneMessage: "Talebiniz ekibimizde. Kısa süre içinde size ulaşacaklar.",
    newChat: "Yeni bir sohbet başlat",
    ticketRef: "Ref:",
    closeChat: "Sohbeti kapat",
    openChat: "Sohbeti aç",
    // Admin
    adminTitle: "Talepler",
    adminSubtitle: "Ulaşılabilirlik, amaç, uyum ve aciliyete göre puanlanır · Europe/Istanbul",
    adminLoginTitle: "Ekip görünümü",
    adminLoginHint: "Ekip erişim token'ını girin (vaka çalışması için stub bearer auth).",
    adminTokenPlaceholder: "Erişim token'ı",
    adminEnter: "Giriş",
    adminTokenInvalid: "Token kabul edilmedi. Geçerli bir erişim token'ı girin.",
    adminLogout: "Çıkış",
    searchPlaceholder: "İsim, şirket, e-posta, özet ara…",
    allTiers: "Tümü",
    allIntents: "Tüm amaçlar",
    allStatuses: "Tüm durumlar",
    todayOnly: "Sadece bugün",
    refresh: "Yenile",
    statTotal: "talep",
    statJunkHidden: "junk gizli",
    funnelTitle: "Bugünün hunisi",
    funnelSessions: "oturum",
    funnelEngaged: "sohbete başlayan",
    funnelEmail: "e-posta alınan",
    funnelFinalized: "gönderilen",
    funnelDeclined: "e-posta reddi",
    funnelFallback: "yedek form",
    funnelLockdown: "kilitleme",
    drawerHistory: "Önceki talepler",
    colSubmitted: "Gönderilme",
    colName: "İsim",
    colCompany: "Şirket",
    colIntent: "Amaç",
    colUrgency: "Aciliyet",
    colTier: "Seviye",
    colScore: "Puan",
    colEmail: "E-posta",
    colStatus: "Durum",
    colSummary: "Özet",
    status_new: "Yeni",
    status_in_review: "İncelemede",
    status_closed: "Kapandı",
    emptyLeads: "Bu görünümle eşleşen talep yok.",
    emptyHint: "Landing sayfasındaki sohbetlerden gelen talepler puanlanıp burada listelenir.",
    drawerWhy: "Neden ulaştılar",
    drawerTier: "Seviye / puan",
    drawerStatus: "Durum",
    drawerReasons: "Puan gerekçeleri",
    drawerReply: "Önerilen yanıt",
    copyReply: "Kopyala",
    enrichPending: "AI notları hazırlanıyor; birkaç saniye sonra yenileyin.",
    enrichFailed: "Bu talep için AI notları oluşturulamadı; aşağıdaki dökümü inceleyin.",
    drawerTranscript: "Konuşma dökümü",
    viewTranscript: "Konuşma dökümünü görüntüle",
    close: "Kapat",
  },
} as const;

export type TranslationKey = keyof (typeof dictionaries)["en"];

interface I18nValue {
  language: Language;
  t: (key: TranslationKey) => string;
  setLanguage: (language: Language) => void;
}

const I18nContext = createContext<I18nValue | null>(null);

function detectInitialLanguage(): Language {
  const stored = localStorage.getItem(LANGUAGE_STORAGE_KEY);
  if (stored === "en" || stored === "tr") return stored;
  return navigator.language?.toLowerCase().startsWith("tr") ? "tr" : "en";
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageState] = useState<Language>(detectInitialLanguage);

  const value: I18nValue = {
    language,
    t: (key) => dictionaries[language][key],
    setLanguage: (next) => {
      localStorage.setItem(LANGUAGE_STORAGE_KEY, next);
      setLanguageState(next);
    },
  };
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nValue {
  const value = useContext(I18nContext);
  if (!value) throw new Error("useI18n must be used inside I18nProvider");
  return value;
}

export function LanguageToggle() {
  const { language, setLanguage } = useI18n();
  return (
    <div className="lang-toggle" role="group" aria-label="Language">
      {(["en", "tr"] as Language[]).map((option) => (
        <button
          key={option}
          className={language === option ? "lang-active" : ""}
          onClick={() => setLanguage(option)}
        >
          {option.toUpperCase()}
        </button>
      ))}
    </div>
  );
}
