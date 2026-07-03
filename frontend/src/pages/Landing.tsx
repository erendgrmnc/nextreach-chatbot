import { CSSProperties, ReactNode, useEffect, useState } from "react";
import { ChatWidget } from "../components/ChatWidget";
import { LanguageToggle, TranslationKey, useI18n } from "../i18n";
import { useCountUp, useReveal } from "../hooks";

const storefrontBrands = [
  "Atelier Mode",
  "Kiln & Oak",
  "Vela Home",
  "Northwind Supply",
  "Bloom & Field",
  "Copperline",
  "Harbor Goods",
  "Mercado Lume",
];

const revenueBars = [38, 54, 42, 66, 58, 80, 72];

interface MetricSpec {
  amount: number;
  suffix: string;
  labelKey: TranslationKey;
}

const metrics: MetricSpec[] = [
  { amount: 38, suffix: "%", labelKey: "metricRepeat" },
  { amount: 12, suffix: "min", labelKey: "metricInstall" },
  { amount: 400, suffix: "+", labelKey: "metricStores" },
];

interface PlanSpec {
  name: string;
  price: string;
  tagKey: TranslationKey;
  featuresKey: TranslationKey;
  popular: boolean;
}

const plans: PlanSpec[] = [
  { name: "Starter", price: "$99", tagKey: "planStarterTag", featuresKey: "planStarterFeatures", popular: false },
  { name: "Growth", price: "$299", tagKey: "planGrowthTag", featuresKey: "planGrowthFeatures", popular: true },
  { name: "Scale", price: "$799", tagKey: "planScaleTag", featuresKey: "planScaleFeatures", popular: false },
];

export function Landing() {
  const { t } = useI18n();
  const [chatOpen, setChatOpen] = useState(false);
  const [navScrolled, setNavScrolled] = useState(false);

  useEffect(() => {
    const onScroll = () => setNavScrolled(window.scrollY > 12);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  const openChat = () => setChatOpen(true);

  return (
    <div className="landing">
      <nav className={`landing-nav ${navScrolled ? "nav-scrolled" : ""}`}>
        <div className="nav-inner">
          <span className="wordmark">
            Next<em>Reach</em>
          </span>
          <div className="nav-actions">
            <LanguageToggle />
            <button className="cta-button" onClick={openChat}>
              {t("contactUs")}
            </button>
          </div>
        </div>
      </nav>

      <header className="hero">
        <div className="hero-copy-col">
          <p className="hero-kicker rise-1">{t("heroKicker")}</p>
          <h1 className="rise-2">
            {t("heroTitleLead")} <em>{t("heroTitleWhy")}</em> {t("heroTitleRest")}
            <br />
            {t("heroTitleTail")}
          </h1>
          <p className="hero-copy rise-3">{t("heroCopy")}</p>
          <div className="hero-actions rise-4">
            <button className="cta-button cta-large" onClick={openChat}>
              {t("heroCTA")}
            </button>
            <a className="ghost-link" href="#plans">
              {t("ctaSecondary")} <span aria-hidden="true">↓</span>
            </a>
          </div>
          <MetricStrip />
        </div>
        <DashboardVignette />
      </header>

      <section className="brand-strip" aria-label={t("stripLabel")}>
        <span className="strip-label">{t("stripLabel")}</span>
        <div className="marquee">
          <div className="marquee-track">
            {[...storefrontBrands, ...storefrontBrands].map((brand, index) => (
              <span key={`${brand}-${index}`} className="brand-mark">
                {brand}
              </span>
            ))}
          </div>
        </div>
      </section>

      <section className="features">
        <Reveal>
          <p className="section-kicker">{t("featuresKicker")}</p>
          <h2 className="section-title">{t("featuresTitle")}</h2>
        </Reveal>
        <div className="feature-grid">
          <FeatureCard delay={0} icon={<FunnelIcon />} titleKey="feature1Title" copyKey="feature1Copy" />
          <FeatureCard delay={120} icon={<PlugIcon />} titleKey="feature2Title" copyKey="feature2Copy" />
          <FeatureCard delay={240} icon={<SparkIcon />} titleKey="feature3Title" copyKey="feature3Copy" />
        </div>
      </section>

      <section className="quote-band">
        <Reveal className="quote-inner">
          <span className="quote-mark" aria-hidden="true">
            “
          </span>
          <blockquote>{t("quoteText")}</blockquote>
          <cite>{t("quoteAuthor")}</cite>
        </Reveal>
      </section>

      <section className="pricing" id="plans">
        <Reveal>
          <p className="section-kicker">{t("pricingKicker")}</p>
          <h2 className="section-title">{t("pricingTitle")}</h2>
          <p className="pricing-note">{t("pricingNote")}</p>
        </Reveal>
        <div className="plan-grid">
          {plans.map((plan, index) => (
            <PlanCard key={plan.name} plan={plan} delay={index * 120} onChat={openChat} />
          ))}
        </div>
      </section>

      <section className="final-cta">
        <Reveal className="final-inner">
          <h2>{t("finalTitle")}</h2>
          <p>{t("finalCopy")}</p>
          <button className="cta-button cta-large" onClick={openChat}>
            {t("heroCTA")}
          </button>
        </Reveal>
      </section>

      <footer className="landing-footer">
        <span>
          © {new Date().getFullYear()} NextReach — {t("footerNote")}
        </span>
        <a href="/admin">{t("teamView")}</a>
      </footer>

      {!chatOpen && (
        <button className="widget-launcher" onClick={openChat} aria-label={t("openChat")}>
          <ChatIcon />
        </button>
      )}
      <ChatWidget open={chatOpen} onClose={() => setChatOpen(false)} />
    </div>
  );
}

function Reveal({
  children,
  delay = 0,
  className = "",
}: {
  children: ReactNode;
  delay?: number;
  className?: string;
}) {
  const { ref, visible } = useReveal<HTMLDivElement>();
  return (
    <div
      ref={ref}
      className={`reveal ${visible ? "is-visible" : ""} ${className}`}
      style={{ transitionDelay: `${delay}ms` }}
    >
      {children}
    </div>
  );
}

function MetricStrip() {
  const { t } = useI18n();
  const { ref, visible } = useReveal<HTMLDivElement>();
  return (
    <div ref={ref} className={`metric-strip reveal ${visible ? "is-visible" : ""}`}>
      {metrics.map((metric) => (
        <MetricItem key={metric.labelKey} metric={metric} started={visible} label={t(metric.labelKey)} />
      ))}
    </div>
  );
}

function MetricItem({
  metric,
  started,
  label,
}: {
  metric: MetricSpec;
  started: boolean;
  label: string;
}) {
  const value = useCountUp(metric.amount, started);
  return (
    <div className="metric">
      <span className="metric-value">
        {value}
        {metric.suffix}
      </span>
      <span className="metric-label">{label}</span>
    </div>
  );
}

// DashboardVignette is a hand-built product still-life: a floating analytics
// card, a hot-lead toast and decorative geometry, all animated in CSS.
function DashboardVignette() {
  const { t } = useI18n();
  return (
    <div className="viz" aria-hidden="true">
      <div className="viz-blob" />
      <div className="viz-ring" />
      <div className="viz-card viz-main">
        <div className="viz-topbar">
          <span className="viz-dot" />
          <span className="viz-dot" />
          <span className="viz-dot" />
          <span className="viz-name">{t("vizTitle")}</span>
        </div>
        <div className="viz-revenue">
          <span className="viz-label">{t("vizRevenue")}</span>
          <span className="viz-amount">$128.4k</span>
        </div>
        <svg className="viz-spark" viewBox="0 0 220 56" fill="none" preserveAspectRatio="none">
          <path
            className="viz-spark-fill"
            d="M2 46 C 22 40, 36 48, 50 38 S 78 18, 98 26 S 132 32, 152 18 S 192 6, 218 10 L 218 54 L 2 54 Z"
          />
          <path
            className="viz-spark-line"
            d="M2 46 C 22 40, 36 48, 50 38 S 78 18, 98 26 S 132 32, 152 18 S 192 6, 218 10"
          />
        </svg>
        <div className="viz-bars">
          {revenueBars.map((height, index) => (
            <span
              key={index}
              style={{ "--bar-height": `${height}%`, "--bar-delay": `${index * 90}ms` } as CSSProperties}
            />
          ))}
        </div>
        <div className="viz-chips">
          <span className="viz-chip">
            <b>3.8%</b> {t("vizConversion")}
          </span>
          <span className="viz-chip">
            <b>+38%</b> {t("vizRepeat")}
          </span>
        </div>
      </div>
      <div className="viz-card viz-toast">
        <span className="viz-toast-flame">🔥</span>
        <div className="viz-toast-copy">
          <strong>{t("vizToastTitle")}</strong>
          <span>{t("vizToastSub")}</span>
        </div>
      </div>
    </div>
  );
}

function FeatureCard({
  icon,
  titleKey,
  copyKey,
  delay,
}: {
  icon: ReactNode;
  titleKey: TranslationKey;
  copyKey: TranslationKey;
  delay: number;
}) {
  const { t } = useI18n();
  return (
    <Reveal delay={delay} className="feature-card">
      <span className="feature-icon">{icon}</span>
      <h3>{t(titleKey)}</h3>
      <p>{t(copyKey)}</p>
    </Reveal>
  );
}

function PlanCard({
  plan,
  delay,
  onChat,
}: {
  plan: PlanSpec;
  delay: number;
  onChat: () => void;
}) {
  const { t } = useI18n();
  const features = t(plan.featuresKey).split("|");
  return (
    <Reveal delay={delay} className={`plan-card ${plan.popular ? "plan-popular" : ""}`}>
      {plan.popular && <span className="plan-flag">{t("planPopular")}</span>}
      <h3 className="plan-name">{plan.name}</h3>
      <p className="plan-tag">{t(plan.tagKey)}</p>
      <p className="plan-price">
        {plan.price}
        <span>{t("planPerMonth")}</span>
      </p>
      <ul className="plan-features">
        {features.map((feature) => (
          <li key={feature}>
            <CheckIcon /> {feature}
          </li>
        ))}
      </ul>
      <button className={plan.popular ? "cta-button" : "ghost-button"} onClick={onChat}>
        {t("planCTA")}
      </button>
    </Reveal>
  );
}

/* ---- inline icons (16/22px stroke marks, inherit currentColor) ---- */

function FunnelIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 5h18l-7 8v5.5L10 21v-8L3 5Z" />
    </svg>
  );
}

function PlugIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M9 7V3M15 7V3M7 7h10v4a5 5 0 0 1-10 0V7ZM12 16v5" />
    </svg>
  );
}

function SparkIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 18 9 12l4 3 7-9" />
      <path d="M15 6h5v5" />
    </svg>
  );
}

function CheckIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="m5 13 4 4L19 7" />
    </svg>
  );
}

function ChatIcon() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M21 12a8 8 0 0 1-8 8H4l2.4-2.9A8 8 0 1 1 21 12Z" />
      <path d="M8.5 11h.01M12 11h.01M15.5 11h.01" strokeWidth="2.4" />
    </svg>
  );
}
