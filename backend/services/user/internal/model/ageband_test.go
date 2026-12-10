package model_test

import (
	"slices"
	"testing"

	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/model"
)

func TestAgeBands(t *testing.T) {
	for _, tc := range []struct {
		months []int
		want   []string
	}{
		{nil, nil},
		{[]int{0}, []string{"0-6"}},
		{[]int{5, 6}, []string{"0-6", "6-12"}},
		{[]int{11, 12}, []string{"6-12", "12-36"}},
		{[]int{35, 36, 71}, []string{"12-36", "36-72"}},
		{[]int{72, 200}, nil},
		{[]int{-3}, []string{"0-6"}},
		{[]int{40, 7, 40, 1}, []string{"0-6", "6-12", "36-72"}},
	} {
		if got := model.AgeBands(tc.months); !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.months, got, tc.want)
		}
	}
}
