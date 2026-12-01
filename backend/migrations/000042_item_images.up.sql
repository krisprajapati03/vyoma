-- One small photo per menu item, shown on the customer QR menu.
-- Where the picture lives:
--   * Cloudinary (production): url + public_id are set, the file is in the restaurant's own folder pos/<name>-<id>/items
--   * the database (local development / no Cloudinary keys): data + content_type are set
-- The admin screen shrinks the picture in the browser (about 800px JPEG); the server refuses anything above 600 KB.
-- Own table so the item list never loads picture bytes.
CREATE TABLE item_images (
    item_id      uuid PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
    content_type text CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    data         bytea,
    url          text,
    public_id    text,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((url IS NOT NULL AND public_id IS NOT NULL) OR (data IS NOT NULL AND content_type IS NOT NULL))
);
