-- +goose Up
-- Support and off-topic turns must hand out real contact details. Canonical
-- facts come from docs/kb: support@nextreach.io, Mon-Fri 09:00-18:00 TRT,
-- first response within 1 business day (4 hours on Scale).

UPDATE answer_templates SET content = 'Support is available at support@nextreach.io and via the in-app chat in your dashboard, Monday to Friday 09:00-18:00 Istanbul time (TRT). The team responds within one business day on Starter and Growth, and within 4 hours on the Scale plan. Issues reported through this chat are logged straight into the support queue.'
    WHERE intent = 'support' AND language = 'en';

UPDATE answer_templates SET content = 'Destek ekibimize support@nextreach.io adresinden veya panonuzdaki uygulama içi sohbetten ulaşabilirsiniz; çalışma saatleri Pazartesi-Cuma 09.00-18.00 (Türkiye saati). Starter ve Growth planlarında bir iş günü, Scale planında 4 saat içinde yanıt verilir. Bu sohbet üzerinden ilettiğiniz sorunlar doğrudan destek kuyruğuna kaydedilir.'
    WHERE intent = 'support' AND language = 'tr';

INSERT INTO answer_templates (intent, language, content) VALUES
    ('other', 'en', 'NextReach provides analytics dashboards for mid-size e-commerce firms. For anything this assistant cannot answer, the team can be reached at support@nextreach.io (Monday to Friday, 09:00-18:00 Istanbul time) - or leave your details here and the right person will follow up.'),
    ('other', 'tr', 'NextReach, orta ölçekli e-ticaret firmaları için analitik panolar sunar. Asistanın yanıtlayamadığı konular için ekibe support@nextreach.io adresinden ulaşabilirsiniz (Pazartesi-Cuma 09.00-18.00, Türkiye saati) - ya da bilgilerinizi buraya bırakın, doğru kişi size dönüş yapsın.');

-- +goose Down
UPDATE answer_templates SET content = 'Our support team typically responds within one business day (within 4 hours on the Scale plan). Once your request is submitted the team will pick it up from the queue.'
    WHERE intent = 'support' AND language = 'en';

UPDATE answer_templates SET content = 'Destek ekibimiz genellikle bir iş günü içinde yanıt verir (Scale planında 4 saat içinde). Talebiniz gönderildikten sonra ekip kuyruktan devralır.'
    WHERE intent = 'support' AND language = 'tr';

DELETE FROM answer_templates WHERE intent = 'other';
