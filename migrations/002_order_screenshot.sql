-- 002_order_screenshot.sql: Support payment screenshot fallback (wiped permanently on approve/reject)
ALTER TABLE orders ADD COLUMN IF NOT EXISTS screenshot_file_id TEXT NOT NULL DEFAULT '';
