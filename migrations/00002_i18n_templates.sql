-- +goose Up
-- Turkish language support: answer templates become (intent, language)-keyed
-- with English as the fallback, and KB keywords gain Turkish aliases.

ALTER TABLE answer_templates ADD COLUMN language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE answer_templates DROP CONSTRAINT answer_templates_intent_key;
ALTER TABLE answer_templates ADD CONSTRAINT answer_templates_intent_language_key UNIQUE (intent, language);

INSERT INTO answer_templates (intent, language, content) VALUES
    ('pricing', 'tr', 'NextReach''in üç planı var: Starter aylık 99 $ (1 mağaza, temel dashboard''lar), Growth aylık 299 $ (5 mağazaya kadar, funnel + kohort analitiği, Shopify/WooCommerce entegrasyonları) ve Scale aylık 799 $ (sınırsız mağaza, API erişimi, özel destek). Yıllık faturalandırma %20 tasarruf sağlar. Tüm planlarda 14 günlük ücretsiz deneme mevcut.'),
    ('demo', 'tr', 'Size ürünü gezdirmekten memnuniyet duyarız. Demo, mağaza kurulumunuza göre uyarlanmış 30 dakikalık bir görüşmedir - talebiniz ekibe ulaşır ulaşmaz planlama yapılır.'),
    ('integration', 'tr', 'NextReach, Growth ve Scale planlarında Shopify ve WooCommerce ile yerleşik entegrasyona sahiptir; Scale planında ayrıca REST API ve CSV içe aktarma bulunur. Çoğu mağaza 15 dakikadan kısa sürede bağlanır.'),
    ('support', 'tr', 'Destek ekibimiz genellikle bir iş günü içinde yanıt verir (Scale planında 4 saat içinde). Talebiniz gönderildikten sonra ekip kuyruktan devralır.'),
    ('partnership', 'tr', 'Ajans ve teknoloji ortaklığı programlarımız var. Şirketiniz hakkında kısaca bilgi verin, ekip sizi ortaklık sorumlumuza yönlendirsin.');

-- Turkish aliases so the P3 tsvector search also recalls Turkish paraphrases.
UPDATE kb_documents SET keywords = keywords || ' fiyat ücret maliyet plan abonelik ne kadar' WHERE title = 'Pricing plans';
UPDATE kb_documents SET keywords = keywords || ' entegrasyon mağaza bağla bağlantı eklenti' WHERE title = 'Shopify and WooCommerce integration';
UPDATE kb_documents SET keywords = keywords || ' analitik gösterge paneli ürün özellik nedir' WHERE title = 'What NextReach does';

-- +goose Down
DELETE FROM answer_templates WHERE language = 'tr';
ALTER TABLE answer_templates DROP CONSTRAINT answer_templates_intent_language_key;
ALTER TABLE answer_templates ADD CONSTRAINT answer_templates_intent_key UNIQUE (intent);
ALTER TABLE answer_templates DROP COLUMN language;
