package model

import "strings"

// mobilePrefixes are the 3-digit national prefixes (with the trunk 0) of Vietnamese mobile
// networks, which is all a sign-in phone may be: a number abroad or a premium line is how
// SMS pumping gets paid. From the numbering plan as of 2026-10 (Viettel 03x 086 096-098,
// MobiFone 070 076-079 089 090 093, VinaPhone 081-085 088 091 094, Vietnamobile 052 056 058
// 092, Gmobile 059 099, Itel 087, Wintel 055); not checked against VNTA's list here: add a
// range when a carrier gets a new one.
var mobilePrefixes = map[string]bool{
	"032": true, "033": true, "034": true, "035": true, "036": true, "037": true, "038": true, "039": true,
	"052": true, "055": true, "056": true, "058": true, "059": true,
	"070": true, "076": true, "077": true, "078": true, "079": true,
	"081": true, "082": true, "083": true, "084": true, "085": true, "086": true, "087": true, "088": true, "089": true,
	"090": true, "091": true, "092": true, "093": true, "094": true, "096": true, "097": true, "098": true, "099": true,
}

// NormalizePhone returns s as +84 and nine digits, accepting 0xxxxxxxxx, 84xxxxxxxxx and
// +84xxxxxxxxx (spaces, dots and hyphens are ignored), or ErrInvalidArgument.
func NormalizePhone(s string) (string, error) {
	s = strings.NewReplacer(" ", "", ".", "", "-", "").Replace(s)
	var national string // with the trunk 0
	switch {
	case strings.HasPrefix(s, "+84"):
		national = "0" + s[3:]
	case strings.HasPrefix(s, "84"):
		national = "0" + s[2:]
	default:
		national = s
	}
	if len(national) != 10 || national[0] != '0' || !allDigits(national) || !mobilePrefixes[national[:3]] {
		return "", ErrInvalidArgument
	}
	return "+84" + national[1:], nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
