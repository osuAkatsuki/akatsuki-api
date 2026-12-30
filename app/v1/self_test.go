package v1

import (
	"reflect"
	"testing"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

func TestEligibleTitlesWith(t *testing.T) {
	premium := uint64(common.UserPrivilegePublic | common.UserPrivilegeNormal | common.UserPrivilegePremium)
	tests := []struct {
		name       string
		privileges uint64
		badges     []int
		want       []string
	}{
		{"nothing", 3, nil, []string{}},
		{"a badge without a title", 3, []int{5}, []string{}},
		{"badges, in the order of the titles", 3, []int{67, 34, 101}, []string{"bot", "designer", "champion"}},
		{"Akatsuki+", premium, []int{104}, []string{"scorewatcher", "premium"}},
	}
	for _, test := range tests {
		got := []string{}
		for _, title := range eligibleTitlesWith(test.privileges, test.badges) {
			got = append(got, title.ID)
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}
