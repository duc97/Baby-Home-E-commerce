-- Synthetic test data (no real customer or supplier data).
-- Categories: R "Sữa & dinh dưỡng" (root) > C "Sữa công thức", plus under R: E (en only, shown
-- in en for vi readers) and V (vi only, hidden: en is required).
-- Products: P3 active in C (2 SKUs), P4 draft unpriced in R, P6 active in R, P7 active in E
-- (en only, so vi readers get en), P8 active in R (vi only, hidden everywhere).
INSERT INTO brands (id, name, slug, origin_country)
VALUES ('0192f5a0-0000-7000-8000-000000000001', 'Nhà Bé Organic', 'nha-be-organic', 'VN');

INSERT INTO categories (id, parent_id, path, sort_order) VALUES
  ('0192f5a0-0000-7000-8000-000000000002', NULL, ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[], 0),
  ('0192f5a0-0000-7000-8000-000000000005', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002', '0192f5a0-0000-7000-8000-000000000005']::uuid[], 1),
  ('0192f5a0-0000-7000-8000-00000000000a', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002', '0192f5a0-0000-7000-8000-00000000000a']::uuid[], 2),
  ('0192f5a0-0000-7000-8000-00000000000b', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002', '0192f5a0-0000-7000-8000-00000000000b']::uuid[], 3);
INSERT INTO category_translations (category_id, locale, name, slug) VALUES
  ('0192f5a0-0000-7000-8000-000000000002', 'vi', 'Sữa & dinh dưỡng', 'sua-dinh-duong'),
  ('0192f5a0-0000-7000-8000-000000000002', 'en', 'Milk & nutrition', 'milk-nutrition'),
  ('0192f5a0-0000-7000-8000-000000000005', 'vi', 'Sữa công thức', 'sua-cong-thuc'),
  ('0192f5a0-0000-7000-8000-000000000005', 'en', 'Infant formula', 'infant-formula'),
  ('0192f5a0-0000-7000-8000-00000000000a', 'en', 'Baby care', 'baby-care'),
  ('0192f5a0-0000-7000-8000-00000000000b', 'vi', 'Chỉ tiếng Việt', 'chi-tieng-viet');

INSERT INTO products (id, brand_id, category_id, category_path, status, listing_price, promotion_restricted) VALUES
  ('0192f5a0-0000-7000-8000-000000000003', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-000000000005',
   ARRAY['0192f5a0-0000-7000-8000-000000000002', '0192f5a0-0000-7000-8000-000000000005']::uuid[], 'ACTIVE', 589000, true),
  ('0192f5a0-0000-7000-8000-000000000004', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[], 'DRAFT', NULL, false),
  ('0192f5a0-0000-7000-8000-000000000006', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[], 'ACTIVE', 120000, false),
  ('0192f5a0-0000-7000-8000-000000000007', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-00000000000a',
   ARRAY['0192f5a0-0000-7000-8000-000000000002', '0192f5a0-0000-7000-8000-00000000000a']::uuid[], 'ACTIVE', 700000, false),
  ('0192f5a0-0000-7000-8000-000000000008', '0192f5a0-0000-7000-8000-000000000001', '0192f5a0-0000-7000-8000-000000000002',
   ARRAY['0192f5a0-0000-7000-8000-000000000002']::uuid[], 'ACTIVE', 50000, false);

-- P3 is for 0–6 months, organic and Vietnamese; the others keep the defaults (any age, no flags).
UPDATE products SET age_max_months = 6, is_organic = true, is_vietnamese = true WHERE id = '0192f5a0-0000-7000-8000-000000000003';

-- Ratings: P3 and P6 count, P4 (draft) does not.
INSERT INTO product_stats (product_id, category_id, rating_sum, rating_count) VALUES
  ('0192f5a0-0000-7000-8000-000000000003', '0192f5a0-0000-7000-8000-000000000005', 9, 2),
  ('0192f5a0-0000-7000-8000-000000000006', '0192f5a0-0000-7000-8000-000000000002', 5, 1),
  ('0192f5a0-0000-7000-8000-000000000004', '0192f5a0-0000-7000-8000-000000000002', 5, 1);

INSERT INTO product_translations (product_id, locale, name, slug, description) VALUES
  ('0192f5a0-0000-7000-8000-000000000003', 'vi', 'Sữa công thức số 1 hữu cơ 800g', 'sua-cong-thuc-so-1-huu-co', 'Cho bé 0–6 tháng.'),
  ('0192f5a0-0000-7000-8000-000000000003', 'en', 'Organic infant formula No.1 800g', 'organic-infant-formula-1', 'For babies 0–6 months.'),
  ('0192f5a0-0000-7000-8000-000000000004', 'vi', 'Bình sữa thử nghiệm', 'binh-sua-thu-nghiem', ''),
  ('0192f5a0-0000-7000-8000-000000000004', 'en', 'Test bottle', 'test-bottle', ''),
  ('0192f5a0-0000-7000-8000-000000000006', 'vi', 'Bình sữa PPSU 120ml', 'binh-sua-ppsu-120ml', ''),
  ('0192f5a0-0000-7000-8000-000000000006', 'en', 'PPSU baby bottle 120ml', 'ppsu-baby-bottle-120ml', ''),
  ('0192f5a0-0000-7000-8000-000000000007', 'en', 'Baby lotion 200ml', 'baby-lotion-200ml', 'Fragrance free.'),
  ('0192f5a0-0000-7000-8000-000000000008', 'vi', 'Khăn ướt chỉ tiếng Việt', 'khan-uot-chi-tieng-viet', '');

-- Renamed products (301 sources). 'sua-cong-thuc-so-1' is P3's old vi slug; vi 'baby-lotion-200ml'
-- is P6's old vi slug and also P7's current en slug, so which one wins depends on the locale.
INSERT INTO product_slug_history (locale, old_slug, product_id) VALUES
  ('vi', 'sua-cong-thuc-so-1', '0192f5a0-0000-7000-8000-000000000003'),
  ('vi', 'baby-lotion-200ml', '0192f5a0-0000-7000-8000-000000000006'),
  -- the draft P4 once had P3's en slug as its vi slug: it must not mask P3 for vi readers
  ('vi', 'organic-infant-formula-1', '0192f5a0-0000-7000-8000-000000000004'),
  -- P6 once had P8's current vi slug: a current slug beats a renamed one in the same locale
  ('vi', 'khan-uot-chi-tieng-viet', '0192f5a0-0000-7000-8000-000000000006');

INSERT INTO skus (id, product_id, sku_code, price, compare_at_price, weight_grams, is_active, sort_order) VALUES
  ('0192f5a0-0000-7000-8000-000000000030', '0192f5a0-0000-7000-8000-000000000003', 'SUA1-800', 589000, 650000, 900, true, 0),
  ('0192f5a0-0000-7000-8000-000000000031', '0192f5a0-0000-7000-8000-000000000003', 'SUA1-400', 329000, NULL, 450, false, 1),
  ('0192f5a0-0000-7000-8000-000000000060', '0192f5a0-0000-7000-8000-000000000006', 'BINH-120', 120000, NULL, 150, true, 0),
  ('0192f5a0-0000-7000-8000-0000000000a7', '0192f5a0-0000-7000-8000-000000000007', 'LOTION-200', 700000, NULL, 250, true, 0);
INSERT INTO sku_translations (sku_id, locale, variant_label) VALUES
  ('0192f5a0-0000-7000-8000-000000000030', 'vi', 'Hộp 800g'),
  ('0192f5a0-0000-7000-8000-000000000030', 'en', '800g can'),
  ('0192f5a0-0000-7000-8000-000000000031', 'vi', 'Hộp 400g'),
  ('0192f5a0-0000-7000-8000-0000000000a7', 'en', 'Pack of 2');

-- A flash sale on SUA1-800 during 11/11 (Vietnam time), a campaign on BINH-120 on 1/12.
INSERT INTO sku_price_schedules (id, sku_id, price, starts_at, ends_at, source, source_ref) VALUES
  ('0192f5a0-0000-7000-8000-000000000070', '0192f5a0-0000-7000-8000-000000000030', 499000,
   '2026-11-11 00:00+07', '2026-11-12 00:00+07', 'FLASH_SALE', '0192f5a0-0000-7000-8000-000000000090'),
  ('0192f5a0-0000-7000-8000-000000000071', '0192f5a0-0000-7000-8000-000000000060', 99000,
   '2026-12-01 00:00+07', '2026-12-02 00:00+07', 'CAMPAIGN', NULL);

-- An active SKU of the draft product P4: priced, but not buyable while P4 is a draft.
INSERT INTO skus (id, product_id, sku_code, price, weight_grams, is_active) VALUES
  ('0192f5a0-0000-7000-8000-000000000040', '0192f5a0-0000-7000-8000-000000000004', 'DRAFT-1', 70000, 100, true);
