package main

import (
	"slices"
	"testing"
)

func TestCategoryFromTheSiteSection(t *testing.T) {
	for _, tc := range []struct{ seg, name, want string }{
		{"sua-bot", "Sữa Meiji Infant Formula 800g (0–12 tháng)", "sua-cong-thuc"},
		{"sua-bot-pha-san", "Sữa bột pha sẵn", "sua"}, // ready to drink: milk, not formula powder
		{"sua-bot-cho-me", "Sữa bầu Similac Mom 400g", "sua-bau"},
		{"sua-tuoi-cac-loai", "Sữa tươi tiệt trùng 180ml", "sua"},
		{"bim-ta-khuyen-mai", "Miếng lót sơ sinh Bobby Newborn 1", "ta"},
		{"khan-uot-kho-vai-kho", "Khăn vải khô đa năng", "ta"},
		{"tam-goi-toan-than", "Sữa tắm gội Johnson's 500ml", "tam-goi"},
		{"nuoc-giat", "Nước giặt xả cho bé 2L", "tam-goi"},
		{"vitamin-va-suc-khoe", "Vitamin D3 K2 dạng xịt", "suc-khoe"},
		{"bo-sung-canxi", "Canxi Nano", "suc-khoe"},
		{"banh-an-dam", "Bánh gạo vị tảo Hijiki 20g", "andam"},
		{"chao-an-dam", "Cháo tươi cá hồi 240g", "andam"},
		{"thoi-trang-tre-em", "Áo bé trai tay ngắn Animo", "quanao"},
		{"bo-mac-ra-ngoai-be-trai", "Bộ cộc tay", "quanao"},
		{"bodysuit-be-gai", "Bodysuit Animo", "quanao"},
		{"do-choi-em-be", "Xe lắc", "dochoi"},
		{"lap-rap-xep-hinh", "Bộ lắp ráp 100 chi tiết", "dochoi"},
		{"the-gioi-binh-sua", "Bình sữa PPSU 240ml", "do-dung"},
		{"chen-muong-binh-tap-an", "Bộ chén muỗng", "do-dung"},
		{"thau-ghe-tam-luoi-tam-non-tam", "Thau tắm gấp gọn", "do-dung"},
		{"may-hut-sua-tui-tru-sua", "Máy hút sữa điện đôi", "cham-soc-me"},
		{"thoi-trang-bau", "Váy bầu công sở", "cham-soc-me"},
		// bo-sung (supplements) must not be read as bo- (outfit sets)
		{"bo-sung-vitamin-khac", "Vitamin tổng hợp", "suc-khoe"},
	} {
		if got := categoryOf(tc.seg, tc.name); got != tc.want {
			t.Errorf("categoryOf(%q, %q) = %q, want %q", tc.seg, tc.name, got, tc.want)
		}
	}
}

// Generic sections say nothing about the product, so its name decides; unknown stays "khac".
func TestCategoryFallsBackToTheName(t *testing.T) {
	for _, tc := range []struct{ seg, name, want string }{
		{"san-pham-cho-be-duoi-2-tuoi", "Sữa bột Aptamil số 1 800g", "sua-cong-thuc"},
		{"sua-bot-sua-nuoc", "Sữa tươi hạt óc chó 180ml", "sua"},
		{"san-pham-cho-be-duoi-2-tuoi", "Bình sữa cổ rộng 240ml", "do-dung"},
		{"san-pham-cho-be-tren-2-tuoi", "Xe đạp thăng bằng", "khac"},
		{"cham-soc-gia-dinh", "Gel bôi trơn", "khac"},
		{"https-concung-com-sua-tuoi-cac-loai-101842-html", "Sữa tươi 1L", "sua"},
	} {
		if got := categoryOf(tc.seg, tc.name); got != tc.want {
			t.Errorf("categoryOf(%q, %q) = %q, want %q", tc.seg, tc.name, got, tc.want)
		}
	}
}

// Found by sampling a real crawl: some sections are broader than their names.
func TestCategoryHandlesBroadSections(t *testing.T) {
	for _, tc := range []struct{ seg, name, want string }{
		{"sua-bot-cho-me", "Combo 2 lon Morinaga số 3 Hương vani (Kodomil), trên 3 tuổi, 800g", "sua-cong-thuc"},
		{"sua-bot-cho-me", "Sữa bầu Similac Mom 400g", "sua-bau"},
		{"sua-bot-cho-me", "Sữa dinh dưỡng cho mẹ 900g", "sua-bau"},
		{"dinh-duong-cho-me", "Nước khoáng La Vie 0.5L", "cham-soc-me"},
		{"dinh-duong-cho-me", "Sữa bầu Frisomum Gold 400g", "sua-bau"},
		{"sua-bot-pha-san", "Sữa Dinh Dưỡng Dutch Lady 110ml (lốc 4 hộp)", "sua"},
		{"dang-nuoc", "Nước rửa bình sữa kháng khuẩn Animo túi 500ml", "tam-goi"},
		{"gummies-and-jelly", "Thực phẩm bảo vệ sức khỏe NEO KIDS GUMMIES K2ALCIUM+", "suc-khoe"},
		{"goi-cho-be", "Gối nằm vải Tencel Animo (25x35cm)", "do-dung"},
		{"xay-yem-an-cho-be", "Bộ 3 yếm chống thấm Animo", "do-dung"},
		{"tam-lot-chong-tham", "Combo 3 tấm lót chống thấm 4 lớp", "do-dung"},
		{"bam-mong-tay-cho-be", "Dụng cụ cắt móng tay cho bé", "tam-goi"},
		{"san-pham-cho-be-tren-2-tuoi", "Sữa Metacare Eco 2+ 850g (2-3 tuổi)", "sua-cong-thuc"},
		{"san-pham-cho-be-tren-2-tuoi", "SPDD công thức ColosBaby Lactoferrin 2+ 800g", "sua-cong-thuc"},
		{"sua-bot-sua-nuoc", "Mì ăn liền Tokyo NoodleN", "andam"},
		{"cham-soc-gia-dinh", "Sữa tươi 180ml lốc 4", "sua"},
	} {
		if got := categoryOf(tc.seg, tc.name); got != tc.want {
			t.Errorf("categoryOf(%q, %q) = %q, want %q", tc.seg, tc.name, got, tc.want)
		}
	}
}

// The retailer sells things that are not goods: membership packages and gift cards.
func TestNotAProduct(t *testing.T) {
	for _, tc := range []struct {
		seg, name string
		want      bool
	}{
		{"ung-dung-me-va-be", "Gói Hội Viên Con Cưng Pink MOM Upgrade", true},
		{"qua-va-the-mua-hang", "Thẻ quà tặng 500k", true},
		{"qua-tang-khong-ban", "Quà tặng kèm", true},
		{"do-choi-em-be", "Thẻ quà tặng 200k", true},
		{"do-choi-em-be", "Xe lắc", false},
		{"sua-bot", "Sữa Meiji 800g", false},
		{"gel-condom", "Bao Cao Su Durex hộp 3 gói", true},
		{"do-choi-em-be", "Gel bôi trơn", false},
	} {
		if got := notAProduct(tc.seg, tc.name); got != tc.want {
			t.Errorf("notAProduct(%q, %q) = %v, want %v", tc.seg, tc.name, got, tc.want)
		}
	}
}

func TestAgeRange(t *testing.T) {
	for name, want := range map[string][]int{
		"Sữa Meiji Infant Formula 800g (0–12 tháng)": {0, 12},
		"Sữa Aptamil số 2 (6-12 tháng)":              {6, 12},
		"Áo bé trai cho bé 1-6 tuổi":                 {12, 72},
		"Bàn chải Jordan Step 2 (3-5 tuổi)":          {36, 60},
		"Áo thun Animo (1-6Y, Trắng)":                {12, 72},
		"Set 2 áo sơ sinh (NB-3M)":                   {0, 3},
		"Giày tập đi (6-12M)":                        {6, 12},
		"Đồ chơi dành cho bé trên 2 tuổi":            {24, noAgeLimit},
		"Bình sữa Bebegrow cho bé từ 3 tháng":        {3, noAgeLimit},
		"Sữa Colosbaby 2+ 800g (từ 2 tuổi)":          {24, noAgeLimit},
		"Bánh dưới 3 tuổi":                           {0, 36},
		"Dầu gội 500ml":                              nil,
		"Sữa (12-6 tháng)":                           nil, // reversed range: ignored, not guessed
		"Tã quần 12-17kg":                            nil, // kg is not an age
	} {
		if got := ageRange(name); !slices.Equal(got, want) {
			t.Errorf("ageRange(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWeightGrams(t *testing.T) {
	for _, tc := range []struct {
		name, cat string
		want      int
	}{
		{"Sữa Meiji 800g", "sua-cong-thuc", 800},
		{"Sữa bột 1.5kg", "sua-cong-thuc", 1500},
		{"Bột ăn dặm 2,5 kg", "andam", 2500},
		{"Dầu gội 400ml", "tam-goi", 400},
		{"Combo 3 hộp 800g", "sua-cong-thuc", 800},
		{"Áo thun Animo", "quanao", 150}, // no size in the name: the category's usual weight
		{"Xe lắc", "dochoi", 400},        // ditto
		{"Gói 0g", "khac", 300},
		{"Gói bột 2g", "andam", 10},  // never lighter than a sachet can be          // nonsense size: default, never 0
		{"Thùng 500kg", "khac", 300}, // implausible: default
		{"Tã 12-17kg", "ta", 1200},   // a body-weight range, not the pack's weight
	} {
		if got := weightGrams(tc.name, tc.cat); got != tc.want {
			t.Errorf("weightGrams(%q, %q) = %d, want %d", tc.name, tc.cat, got, tc.want)
		}
	}
}

func TestFlags(t *testing.T) {
	if !isOrganic("Sữa Organic 800g") || !isOrganic("Bột ăn dặm hữu cơ") || isOrganic("Sữa thường") {
		t.Error("organic detection")
	}
	if !isBPAFree("Bình sữa PPSU BPA Free") || !isBPAFree("Ly không BPA") || isBPAFree("Bình sữa thủy tinh") {
		t.Error("BPA-free detection")
	}
}

// §13: no promotions on formula for children under 24 months, nor on feeding bottles and teats.
// The check errs towards restricting.
func TestPromotionRestricted(t *testing.T) {
	for _, tc := range []struct {
		cat, name string
		age       []int
		want      bool
	}{
		{"sua-cong-thuc", "Sữa bột số 1", []int{0, 12}, true},
		{"sua-cong-thuc", "Sữa bột (12-24 tháng)", []int{12, 24}, true},
		{"sua-cong-thuc", "Sữa bột không rõ tuổi", nil, true},
		{"sua-cong-thuc", "Sữa bột (3-5 tuổi)", []int{36, 60}, false},
		{"sua-cong-thuc", "Sữa 2+ (từ 2 tuổi)", []int{24, noAgeLimit}, false}, // 24 months and up: outside the rule
		{"do-dung", "Bình sữa cho bé từ 3 tháng", []int{3, noAgeLimit}, true}, // used from 3 months: under-24 children use it
		{"do-dung", "Bình sữa PPSU 240ml", nil, true},
		{"do-dung", "Núm ty silicone", []int{0, 6}, true},
		{"do-dung", "Nước rửa bình sữa 500ml", nil, false}, // a cleaner, not a bottle
		{"do-dung", "Ty ngậm silicone", nil, false},        // a pacifier is not a teat
		// name variants a review found unflagged
		{"do-dung", "Combo 2 Bình sữa Philips Avent 260ml", nil, true},
		{"do-dung", "Vỉ 2 núm ty Wesser size S", nil, true},
		{"do-dung", "Philips Avent Bình sữa Natural 125ml", []int{0, 6}, true},
		{"do-dung", "Núm vú silicone Kuku cho bé 6M+", []int{6, noAgeLimit}, true},
		{"do-dung", "Máy tiệt trùng bình sữa Philips", nil, false}, // an appliance
		{"do-dung", "Hộp đựng núm ty", nil, false},                 // a case
		{"sua", "Sữa tươi 180ml", nil, false},
		{"quanao", "Áo thun", nil, false},
	} {
		if got := promotionRestricted(tc.cat, tc.name, tc.age); got != tc.want {
			t.Errorf("promotionRestricted(%q, %q, %v) = %v, want %v", tc.cat, tc.name, tc.age, got, tc.want)
		}
	}
}

func TestAudience(t *testing.T) {
	for _, tc := range []struct{ cat, name, want string }{
		{"sua-bau", "Sữa bầu Similac Mom", "PREGNANCY"},
		{"cham-soc-me", "Váy bầu công sở", "PREGNANCY"},
		{"cham-soc-me", "Máy hút sữa điện đôi", "MOTHER"},
		{"sua-cong-thuc", "Sữa bột số 1", "BABY"},
		{"quanao", "Áo thun", "BABY"},
	} {
		if got := audience(tc.cat, tc.name); got != tc.want {
			t.Errorf("audience(%q, %q) = %q, want %q", tc.cat, tc.name, got, tc.want)
		}
	}
}

func TestBrandKey(t *testing.T) {
	for in, want := range map[string]string{
		"Pigeon": "pigeon", "ConCung Good": "concung-good", "Đại Phát Tài": "dai-phat-tai",
		"  ": "other", "": "other", "SAPPE": "sappe", "Johnson's": "johnson-s",
	} {
		if got := brandKey(in); got != want {
			t.Errorf("brandKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// Found by a review of the seeded data: formula under another name, candy filed as weaning
// food, adult goods, and a body-weight range read as a pack weight.
func TestReviewFindings(t *testing.T) {
	for _, tc := range []struct{ seg, name, want string }{
		{"san-pham-cho-be-duoi-2-tuoi", "Nan InfiniPro A2 SPDDCT số 2 800g (6-12 tháng)", "sua-cong-thuc"},
		{"san-pham-cho-be-duoi-2-tuoi", "SPDD công thức Nuvi Grow 2+ 800g", "sua-cong-thuc"},
		{"keo", "Kẹo dẻo Haribo 80g", "khac"},
		{"banh-an-dam", "Bánh gạo vị tảo Hijiki 20g", "andam"},
	} {
		if got := categoryOf(tc.seg, tc.name); got != tc.want {
			t.Errorf("categoryOf(%q, %q) = %q, want %q", tc.seg, tc.name, got, tc.want)
		}
	}
	for name, want := range map[string]bool{
		"Tã dán người lớn Confidence M8": true,
		"Ensure Gold 850g":               true,
		"Nước súc miệng Listerine 750ml": true,
		"Tã dán Bobby size M":            false,
	} {
		if got := notAProduct("san-pham-cho-be-tren-2-tuoi", name); got != want {
			t.Errorf("notAProduct(%q) = %v, want %v", name, got, want)
		}
	}
	for _, tc := range []struct {
		name, cat string
		want      int
	}{
		{"Tã quần Huggies XXL (>15kg) 22 miếng", "ta", 1200},
		{"Tã dán Bobby (trên 13kg)", "ta", 1200},
		{"Tã quần Merries XL 12-17kg", "ta", 1200},
		{"Tã Moony 15kg+ 36 miếng", "ta", 1200},
		{"Bột ăn dặm 200g", "andam", 200},
	} {
		if got := weightGrams(tc.name, tc.cat); got != tc.want {
			t.Errorf("weightGrams(%q) = %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := ageRange("Sữa GrowPLUS+ Xanh 2+ tuổi 900g"); len(got) != 2 || got[0] != 24 || got[1] != noAgeLimit {
		t.Errorf("ageRange(2+ tuổi) = %v", got)
	}
}

func TestShelfLife(t *testing.T) {
	if shelfLifeMonths("sua-cong-thuc") != 18 || shelfLifeMonths("quanao") != 0 || shelfLifeMonths("dochoi") != 0 || shelfLifeMonths("khac") != 0 {
		t.Error("shelf life by category")
	}
}
