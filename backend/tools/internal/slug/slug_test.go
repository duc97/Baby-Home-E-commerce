package slug

import "testing"

func TestMake(t *testing.T) {
	for in, want := range map[string]string{
		"Sữa Meiji Infant Formula 800g (0–12 tháng)": "sua-meiji-infant-formula-800g-0-12-thang",
		"Đồ chơi gỗ ĐẸP":                             "do-choi-go-dep", // đ/Đ do not decompose
		"Johnson's Baby & Marcus":                    "johnson-s-baby-marcus",
		"  --Xe lắc--  ":                             "xe-lac",
		"Bánh gạo vị tảo Hijiki 20g":                 "banh-gao-vi-tao-hijiki-20g",
	} {
		if got := Make(in); got != want {
			t.Errorf("Make(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFold(t *testing.T) {
	for in, want := range map[string]string{
		"Sữa Meiji (0–12 tháng)": "sua meiji (0-12 thang)", // the en dash becomes a plain dash
		"Đồ chơi 1.5kg":          "do choi 1.5kg",
		"Bé 1-6 TUỔI":            "be 1-6 tuoi",
	} {
		if got := Fold(in); got != want {
			t.Errorf("Fold(%q) = %q, want %q", in, got, want)
		}
	}
}
