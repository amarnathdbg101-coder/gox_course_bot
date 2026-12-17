-- 001_init.sql: Production schema for CourseBot (PostgreSQL)

CREATE TABLE IF NOT EXISTS users (
    telegram_id BIGINT PRIMARY KEY,
    username    TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS courses (
    id            BIGSERIAL PRIMARY KEY,
    title         TEXT NOT NULL,
    description   TEXT NOT NULL DEFAULT '',
    price_paise   BIGINT NOT NULL CHECK (price_paise >= 0),
    channel_id    BIGINT NOT NULL,
    validity_days INT NOT NULL DEFAULT 0,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS course_demos (
    id           BIGSERIAL PRIMARY KEY,
    course_id    BIGINT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    res_type     TEXT NOT NULL CHECK (res_type IN ('pdf', 'video', 'text', 'link')),
    title        TEXT NOT NULL,
    tg_file_id   TEXT NOT NULL DEFAULT '',
    content_text TEXT NOT NULL DEFAULT '',
    sort_order   INT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_course_demos_course ON course_demos (course_id, sort_order, id);

CREATE TABLE IF NOT EXISTS coupons (
    code         TEXT PRIMARY KEY,
    discount_pct INT NOT NULL CHECK (discount_pct BETWEEN 1 AND 100),
    max_uses     INT NOT NULL DEFAULT 100,
    used_count   INT NOT NULL DEFAULT 0,
    expires_at   TIMESTAMPTZ,
    is_active    BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE IF NOT EXISTS orders (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(telegram_id),
    course_id    BIGINT NOT NULL REFERENCES courses(id),
    amount_paise BIGINT NOT NULL,
    coupon_code  TEXT NOT NULL DEFAULT '',
    utr          TEXT UNIQUE,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'rejected')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    paid_at      TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders (status, created_at DESC);

CREATE TABLE IF NOT EXISTS enrollments (
    user_id     BIGINT NOT NULL REFERENCES users(telegram_id),
    course_id   BIGINT NOT NULL REFERENCES courses(id),
    invite_link TEXT NOT NULL DEFAULT '',
    expires_at  TIMESTAMPTZ,
    unlocked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, course_id)
);
CREATE INDEX IF NOT EXISTS idx_enrollments_expires ON enrollments (expires_at) WHERE expires_at IS NOT NULL;
