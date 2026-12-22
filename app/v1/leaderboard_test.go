package v1

import (
	"reflect"
	"testing"
)

func TestLatestRanks(t *testing.T) {
	captures := []rankCapture{
		{UserID: 1, Place: 7},
		{UserID: 2, Place: 3},
		{UserID: 3, Place: 0},
		{UserID: 1, Place: 5},
		{UserID: 2, Place: 0}, // lost their rank since
		{UserID: 3, Place: 9},
	}
	want := map[int]int{1: 5, 3: 9}
	if got := latestRanks(captures); !reflect.DeepEqual(got, want) {
		t.Errorf("latestRanks = %v, want %v", got, want)
	}
}
