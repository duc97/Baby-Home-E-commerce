// Package slug turns names into URL slugs. catalogseed writes them and catalogbulk predicts them,
// so both must use this one function.
package slug

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Make turns a name into a URL slug: lower case, diacritics removed (NFD then drop the
// combining marks; đ is a letter of its own, not d plus a mark), anything else becomes "-".
func Make(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r == 'đ':
			r = 'd'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}

// Fold lowercases s and strips its diacritics (đ becomes d), keeping every other character
// and turning en/em dashes into "-". Patterns such as "0-12 thang" still see the dash and
// the digits, which Make would flatten.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r == 'đ':
			r = 'd'
		case r == '–' || r == '—' || r == '−':
			r = '-'
		}
		b.WriteRune(r)
	}
	return b.String()
}
