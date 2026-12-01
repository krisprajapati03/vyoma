-- One small photo per menu item, shown on the customer QR menu. The admin screen shrinks the picture in the browser
-- (about 800px wide JPEG, well under 200 KB) and the server refuses anything above 600 KB.
-- Kept in its own table so the item list never loads picture bytes.
CREATE TABLE item_images (
    item_id      uuid PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    data         bytea NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now()
);
