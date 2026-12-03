-- =====================================================================
-- 000003 CATALOG schema: menu, sizes, add-ons, areas and tables.
-- The menu belongs to the brand; an outlet can override price / availability. Tax is on the bill, not on items.
-- =====================================================================

CREATE TABLE catalog.categories (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id   bigint NOT NULL REFERENCES core.brands(id) ON DELETE CASCADE,
    name       text NOT NULL,
    sort_order int NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX categories_brand_idx ON catalog.categories(brand_id);

CREATE TABLE catalog.items (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id    bigint NOT NULL REFERENCES core.brands(id) ON DELETE CASCADE,
    category_id bigint NOT NULL REFERENCES catalog.categories(id),
    name        text NOT NULL,
    description text,
    food_type   text NOT NULL DEFAULT 'veg' CHECK (food_type IN ('veg','non_veg','egg','none')),
    -- unit: price is per piece / plate. weight: price is per 1 kg and the order line keeps the grams (sweets)
    sold_by     text NOT NULL DEFAULT 'unit' CHECK (sold_by IN ('unit','weight')),
    price       bigint NOT NULL CHECK (price >= 0),          -- paise, base price
    outside_gst boolean NOT NULL DEFAULT false,              -- alcohol / MRP items billed without GST
    image_url   text,
    sort_order  int NOT NULL DEFAULT 0,
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX items_brand_category_idx ON catalog.items(brand_id, category_id);

-- One small photo per item for the QR menu. Cloudinary (url + public_id) in production, or the bytes in this
-- table (data + content_type) when there are no Cloudinary keys. Own table so the item list never loads bytes.
CREATE TABLE catalog.item_images (
    item_id      bigint PRIMARY KEY REFERENCES catalog.items(id) ON DELETE CASCADE,
    content_type text CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    data         bytea,
    url          text,
    public_id    text,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((url IS NOT NULL AND public_id IS NOT NULL) OR (data IS NOT NULL AND content_type IS NOT NULL))
);

CREATE TABLE catalog.item_variants (                          -- sizes: Half / Full, Small / Large
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    item_id    bigint NOT NULL REFERENCES catalog.items(id) ON DELETE CASCADE,
    name       text NOT NULL,
    price      bigint NOT NULL CHECK (price >= 0),
    sort_order int NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true
);
CREATE INDEX item_variants_item_idx ON catalog.item_variants(item_id);

CREATE TABLE catalog.modifier_groups (                        -- add-on groups: "Extra toppings", "Spice level"
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    brand_id   bigint NOT NULL REFERENCES core.brands(id) ON DELETE CASCADE,
    name       text NOT NULL,
    min_select int NOT NULL DEFAULT 0,
    max_select int NOT NULL DEFAULT 1,
    sort_order int NOT NULL DEFAULT 0
);
CREATE INDEX modifier_groups_brand_idx ON catalog.modifier_groups(brand_id);

CREATE TABLE catalog.modifiers (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    group_id   bigint NOT NULL REFERENCES catalog.modifier_groups(id) ON DELETE CASCADE,
    name       text NOT NULL,
    price      bigint NOT NULL DEFAULT 0 CHECK (price >= 0),
    sort_order int NOT NULL DEFAULT 0,
    is_active  boolean NOT NULL DEFAULT true
);
CREATE INDEX modifiers_group_idx ON catalog.modifiers(group_id);

CREATE TABLE catalog.item_modifier_groups (
    item_id  bigint NOT NULL REFERENCES catalog.items(id) ON DELETE CASCADE,
    group_id bigint NOT NULL REFERENCES catalog.modifier_groups(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, group_id)
);

CREATE TABLE catalog.outlet_items (                           -- per-outlet override
    outlet_id    bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    item_id      bigint NOT NULL REFERENCES catalog.items(id) ON DELETE CASCADE,
    price        bigint CHECK (price >= 0),                   -- NULL = use the brand price
    is_available boolean NOT NULL DEFAULT true,
    PRIMARY KEY (outlet_id, item_id)
);

CREATE TABLE catalog.areas (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    name       text NOT NULL,
    sort_order int NOT NULL DEFAULT 0
);
CREATE INDEX areas_outlet_idx ON catalog.areas(outlet_id);

CREATE TABLE catalog.dining_tables (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id  bigint NOT NULL REFERENCES core.outlets(id) ON DELETE CASCADE,
    area_id    bigint REFERENCES catalog.areas(id) ON DELETE SET NULL,
    name       text NOT NULL,                                 -- "T1", "A-4"
    seats      int NOT NULL DEFAULT 4,
    status     text NOT NULL DEFAULT 'free' CHECK (status IN ('free','occupied','bill_requested','blocked')),
    qr_token   text NOT NULL UNIQUE,                          -- long random token in the table QR, can be regenerated
    is_active  boolean NOT NULL DEFAULT true,
    UNIQUE (outlet_id, name)
);
CREATE INDEX dining_tables_area_idx ON catalog.dining_tables(area_id);

CREATE TRIGGER categories_updated BEFORE UPDATE ON catalog.categories FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
CREATE TRIGGER items_updated      BEFORE UPDATE ON catalog.items      FOR EACH ROW EXECUTE FUNCTION core.set_updated_at();
