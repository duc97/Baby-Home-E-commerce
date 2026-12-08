package model_test

import (
	"errors"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0912345678":      "+84912345678",
		"+84912345678":    "+84912345678",
		"84912345678":     "+84912345678",
		"091 234.56-78":   "+84912345678",
		"0321234567":      "+84321234567",
		"+84 84 123 4567": "+84841234567", // VinaPhone 084
	} {
		if got, err := model.NormalizePhone(in); err != nil || got != want {
			t.Errorf("NormalizePhone(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "+14155550123", "+447911123456", // abroad: SMS pumping
		"0123456789", "0412345678", "0612345678", "0112345678", // not a mobile prefix
		"091234567", "09123456789", // wrong length
		"+849123456a8", "09123456 8x", "+0912345678",
		"+840912345678", // trunk 0 kept after +84
	} {
		if got, err := model.NormalizePhone(in); !errors.Is(err, model.ErrInvalidArgument) {
			t.Errorf("NormalizePhone(%q) = %q, %v; want invalid argument", in, got, err)
		}
	}
}
