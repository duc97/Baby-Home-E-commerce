// Command contentseed loads three sample articles into content's dev database, so the storefront's article pages have
// something to read until the staff API exists (B8.1 PR2). Deterministic and safe to repeat: every row has a fixed id and an
// existing one is left alone. The text is sample text, not advice.
//
// Dev only — it refuses any database that is not on this machine:
//
//	CONTENT_SEED_DATABASE_URL=postgres://content_app:dev_only@127.0.0.1:5432/content?sslmode=disable \
//	  go run ./tools/contentseed
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/duc97/Baby-Home-E-commerce/backend/tools/internal/devdb"
)

const seed = `
INSERT INTO authors (id, name, role) VALUES ('00000000-0000-4000-8000-0000000a0001', 'Điều dưỡng Phạm Thu Hà',
  '{"vi": "Chuyên khoa Nhi · 12 năm kinh nghiệm", "en": "Paediatric nurse · 12 years of experience"}') ON CONFLICT (id) DO NOTHING;

INSERT INTO tags (id, slug, names) VALUES
  ('00000000-0000-4000-8000-0000000a1001', 'an-dam', '{"vi": "Ăn dặm", "en": "Weaning"}'),
  ('00000000-0000-4000-8000-0000000a1002', 'giac-ngu', '{"vi": "Giấc ngủ", "en": "Sleep"}'),
  ('00000000-0000-4000-8000-0000000a1003', 'suc-khoe', '{"vi": "Sức khỏe", "en": "Health"}') ON CONFLICT (id) DO NOTHING;

INSERT INTO articles (id, author_id, status, read_minutes, published_at) VALUES
  ('00000000-0000-4000-8000-0000000a2001', '00000000-0000-4000-8000-0000000a0001', 'PUBLISHED', 5, '2026-08-28 03:00+00'),
  ('00000000-0000-4000-8000-0000000a2002', '00000000-0000-4000-8000-0000000a0001', 'PUBLISHED', 7, '2026-08-20 03:00+00'),
  ('00000000-0000-4000-8000-0000000a2003', '00000000-0000-4000-8000-0000000a0001', 'PUBLISHED', 4, '2026-08-10 03:00+00') ON CONFLICT (id) DO NOTHING;

INSERT INTO article_tags (article_id, tag_id) VALUES
  ('00000000-0000-4000-8000-0000000a2001', '00000000-0000-4000-8000-0000000a1001'),
  ('00000000-0000-4000-8000-0000000a2002', '00000000-0000-4000-8000-0000000a1002'),
  ('00000000-0000-4000-8000-0000000a2003', '00000000-0000-4000-8000-0000000a1003') ON CONFLICT DO NOTHING;

INSERT INTO article_translations (article_id, locale, title, slug, excerpt, body) VALUES
  ('00000000-0000-4000-8000-0000000a2001', 'vi', 'Bắt đầu ăn dặm: 7 điều mẹ nên chuẩn bị', 'bat-dau-an-dam-7-dieu-me-nen-chuan-bi',
   'Thời điểm phù hợp, dấu hiệu bé đã sẵn sàng và thực đơn tuần đầu tiên cho bé tròn 6 tháng.',
   '[{"type":"text","text":"Tổ chức Y tế Thế giới khuyến nghị cho bé bú mẹ hoàn toàn trong 6 tháng đầu và bắt đầu ăn dặm khi bé tròn 6 tháng. Mốc thời gian này là hướng dẫn chung, còn thời điểm phù hợp nhất vẫn phụ thuộc vào từng bé."},
     {"type":"heading","text":"Dấu hiệu bé đã sẵn sàng"},
     {"type":"text","text":"Bé sẵn sàng ăn dặm thường ngồi vững khi có điểm tựa, giữ đầu thẳng, đưa tay với đồ ăn và không còn phản xạ đẩy lưỡi khi mẹ chạm thìa vào môi."},
     {"type":"quote","text":"Ăn dặm trong năm đầu là để bé làm quen, không phải để thay thế sữa."},
     {"type":"heading","text":"7 điều mẹ nên chuẩn bị"},
     {"type":"list","items":[
       {"title":"Ghế ăn có đai an toàn.","text":"Bé ngồi thẳng lưng giúp giảm nguy cơ hóc và tạo thói quen ăn đúng chỗ."},
       {"title":"Bộ thìa bát mềm.","text":"Chọn silicone hoặc nhựa không BPA, thìa nông lòng vừa miệng bé."},
       {"title":"Yếm và thảm lót sàn.","text":"Bé sẽ bôi bẩn, và điều đó là bình thường."},
       {"title":"Thực đơn tuần đầu đơn giản.","text":"Mỗi lần chỉ giới thiệu một nguyên liệu mới, theo dõi 3 ngày để phát hiện dị ứng."},
       {"title":"Cốc tập uống nước.","text":"Từ 6 tháng bé có thể uống vài thìa nước sau bữa ăn."},
       {"title":"Sổ theo dõi.","text":"Ghi lại món đã thử, lượng ăn và phản ứng của bé để trao đổi với bác sĩ khi cần."},
       {"title":"Sự kiên nhẫn của mẹ.","text":"Bé có thể từ chối một món tới 10 lần trước khi chấp nhận. Đừng ép."}]}]'),
  ('00000000-0000-4000-8000-0000000a2001', 'en', 'Starting solids: 7 things to prepare', 'starting-solids-7-things-to-prepare',
   'The right time, the signs your baby is ready and the first week''s menu for a baby who has just turned 6 months.',
   '[{"type":"text","text":"The World Health Organization recommends exclusive breastfeeding for the first 6 months and starting solids at 6 months. This is general guidance; the right time still depends on your baby."},
     {"type":"heading","text":"Signs your baby is ready"},
     {"type":"text","text":"A baby who is ready sits steadily with support, holds their head up, reaches for food and no longer pushes the spoon out with their tongue."},
     {"type":"quote","text":"Solids in the first year are for getting used to food, not for replacing milk."},
     {"type":"heading","text":"7 things to prepare"},
     {"type":"list","items":[
       {"title":"A high chair with a safety strap.","text":"Sitting upright lowers the risk of choking."},
       {"title":"Soft spoons and bowls.","text":"Silicone or BPA-free plastic, with a shallow spoon."},
       {"title":"A bib and a floor mat.","text":"Babies make a mess, and that is normal."},
       {"title":"A simple first-week menu.","text":"One new food at a time; wait 3 days to spot an allergy."},
       {"title":"A training cup.","text":"From 6 months a few spoons of water after a meal."},
       {"title":"A diary.","text":"Write down what was tried, how much was eaten and the reaction."},
       {"title":"Patience.","text":"A baby may refuse a food up to 10 times. Do not force it."}]}]'),
  ('00000000-0000-4000-8000-0000000a2002', 'vi', 'Giúp bé ngủ xuyên đêm mà mẹ không kiệt sức', 'giup-be-ngu-xuyen-dem',
   'Nội dung mẫu cho môi trường dev.', '[{"type":"text","text":"Nội dung mẫu cho môi trường dev, không phải lời khuyên y tế."}]'),
  ('00000000-0000-4000-8000-0000000a2003', 'vi', 'Chăm da bé mùa hanh khô ở miền Bắc', 'cham-da-be-mua-hanh-kho',
   'Nội dung mẫu cho môi trường dev.', '[{"type":"text","text":"Nội dung mẫu cho môi trường dev, không phải lời khuyên y tế."}]')
ON CONFLICT (article_id, locale) DO NOTHING`

func main() {
	if err := run(os.Getenv("CONTENT_SEED_DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, "contentseed:", err)
		os.Exit(1)
	}
}

func run(dsn string) error {
	if dsn == "" {
		return fmt.Errorf("set CONTENT_SEED_DATABASE_URL (a postgres:// URL to the local dev database)")
	}
	if !devdb.IsLocalDSN(dsn) {
		return fmt.Errorf("refusing a database that is not on this machine: seed data never goes past dev")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, seed); err != nil { // one simple-protocol round trip: several statements, no arguments
		return err
	}
	fmt.Println("seeded 3 articles (one in vi and en, two in vi only)")
	return nil
}
