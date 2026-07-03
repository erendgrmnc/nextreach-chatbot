-- +goose Up

CREATE TABLE entities (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email        TEXT NOT NULL UNIQUE,
    name         TEXT NOT NULL DEFAULT '',
    company      TEXT NOT NULL DEFAULT '',
    company_size TEXT NOT NULL DEFAULT '',
    verified     BOOLEAN NOT NULL DEFAULT FALSE, -- magic-link verification seam (production)
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_token UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    entity_id     UUID REFERENCES entities(id), -- nullable: binds at email capture
    ip_hash       TEXT NOT NULL DEFAULT '',
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE contact_requests (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_id     UUID NOT NULL REFERENCES entities(id),
    intent        TEXT NOT NULL,
    problem       TEXT NOT NULL DEFAULT '',
    urgency       TEXT NOT NULL DEFAULT '',
    qualifiers    JSONB NOT NULL DEFAULT '{}', -- filled + declined slot snapshot
    score         INT NOT NULL DEFAULT 0,
    tier          TEXT NOT NULL DEFAULT 'Cold',
    status        TEXT NOT NULL DEFAULT 'new',
    summary       TEXT NOT NULL DEFAULT '',
    suggested_reply TEXT NOT NULL DEFAULT '',
    spam_score    REAL NOT NULL DEFAULT 0,
    enrich_status TEXT NOT NULL DEFAULT 'pending',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX contact_requests_dedup_idx ON contact_requests (entity_id, status, created_at);

CREATE TABLE conversations (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id         UUID NOT NULL REFERENCES sessions(id),
    entity_id          UUID REFERENCES entities(id),          -- nullable: binds at email capture
    contact_request_id UUID REFERENCES contact_requests(id),  -- N:1 - enables recovery/dedup
    status             TEXT NOT NULL DEFAULT 'active',
    state              JSONB NOT NULL DEFAULT '{}',           -- server-authoritative slot state
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE messages (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id),
    role            TEXT NOT NULL, -- user | assistant | tool
    content         TEXT NOT NULL DEFAULT '',
    tool_call_id    TEXT NOT NULL DEFAULT '',
    tool_name       TEXT NOT NULL DEFAULT '',
    args            JSONB, -- tool-call arguments; lets the OpenAI-compatible loop replay
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX messages_conversation_idx ON messages (conversation_id, created_at);

CREATE TABLE events (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID REFERENCES sessions(id),
    type       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE kb_documents (
    id       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title    TEXT NOT NULL,
    content  TEXT NOT NULL,
    keywords TEXT NOT NULL DEFAULT '', -- aliases folded into tsv for paraphrase recall
    tsv      TSVECTOR GENERATED ALWAYS AS (to_tsvector('english', title || ' ' || content || ' ' || keywords)) STORED
);

CREATE INDEX kb_documents_tsv_idx ON kb_documents USING GIN (tsv);

CREATE TABLE answer_templates (
    id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    intent  TEXT NOT NULL UNIQUE,
    content TEXT NOT NULL
);

INSERT INTO answer_templates (intent, content) VALUES
    ('pricing',     'NextReach has three plans: Starter at $99/mo (1 store, core dashboards), Growth at $299/mo (up to 5 stores, funnel + cohort analytics, Shopify/WooCommerce integrations), and Scale at $799/mo (unlimited stores, API access, dedicated support). Annual billing saves 20%. A 14-day free trial is available on every plan.'),
    ('demo',        'We would love to show you around. A demo is a 30-minute call with a product specialist, tailored to your store setup - the team will schedule it as soon as your request reaches them.'),
    ('integration', 'NextReach integrates natively with Shopify and WooCommerce on the Growth and Scale plans, plus a REST API and CSV import on Scale. Most stores are connected in under 15 minutes.'),
    ('support',     'Our support team typically responds within one business day (within 4 hours on the Scale plan). Once your request is submitted the team will pick it up from the queue.'),
    ('partnership', 'We run agency and technology partnership programs. Share a little about your company and the team will route you to our partnerships lead.');

INSERT INTO kb_documents (title, content, keywords) VALUES
    ('Pricing plans', 'Starter $99/mo for 1 store. Growth $299/mo for up to 5 stores with funnel and cohort analytics. Scale $799/mo unlimited stores with API access. Annual billing saves 20%. 14-day free trial.', 'price cost plan subscription fee how much money'),
    ('Shopify and WooCommerce integration', 'Native Shopify and WooCommerce integrations are included in Growth and Scale plans. Connect a store in under 15 minutes. REST API available on Scale.', 'webshop e-commerce store connect integrate api plugin'),
    ('What NextReach does', 'NextReach provides analytics dashboards for mid-size e-commerce firms: revenue, funnel, cohort and product analytics in one place.', 'analytics dashboard product features what is');

-- +goose Down
DROP TABLE answer_templates;
DROP TABLE kb_documents;
DROP TABLE events;
DROP TABLE messages;
DROP TABLE conversations;
DROP TABLE contact_requests;
DROP TABLE sessions;
DROP TABLE entities;
