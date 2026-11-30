-- Bytewise collation keeps the cursor ordering stable across database locales.
CREATE INDEX products_capacity_page ON products
    (region_id COLLATE "C", code COLLATE "C", id COLLATE "C");
