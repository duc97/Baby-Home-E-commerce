package handler

import "testing"

func TestMasks(t *testing.T) {
	for in, want := range map[string]string{"+84912345678": "+849*****678", "123": "***", "": ""} {
		if got := maskPhone(in); got != want {
			t.Errorf("maskPhone(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"Nguyễn Văn An": "N*** V*** A***", "": ""} {
		if got := maskName(in); got != want {
			t.Errorf("maskName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"12 Lê Lợi, Phường Bến Nghé, Quận 1, TP Hồ Chí Minh": "TP Hồ Chí Minh", "no comma": ""} {
		if got := provinceOf(in); got != want {
			t.Errorf("provinceOf(%q) = %q, want %q", in, got, want)
		}
	}
}
