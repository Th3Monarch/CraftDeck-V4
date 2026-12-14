package version

import (
	"reflect"
	"testing"
)

func TestSortDescMixedLegacyAndCalVer(t *testing.T) {
	input := []string{
		"1.9.4",
		"1.21.1",
		"26.4-rc-1",
		"1.21.11",
		"26.1.2",
		"1.20.4",
		"26.4",
		"1.21",
		"1.8.8",
	}
	SortDesc(input)

	expected := []string{
		"26.4",
		"26.4-rc-1",
		"26.1.2",
		"1.21.11",
		"1.21.1",
		"1.21",
		"1.20.4",
		"1.9.4",
		"1.8.8",
	}
	if !reflect.DeepEqual(input, expected) {
		t.Fatalf("SortDesc mismatch:\n got: %v\nwant: %v", input, expected)
	}
}

func TestJavaRequirement(t *testing.T) {
	cases := []struct {
		ver     string
		wantMin int
	}{
		{"26.4", 25},
		{"26.1.2", 25},
		{"1.21.11", 21},
		{"1.20.5", 21},
		{"1.20.4", 17},
		{"1.18.2", 17},
		{"1.17.1", 16},
		{"1.16.5", 8},
		{"1.12.2", 8},
	}

	for _, tc := range cases {
		gotMin, _ := JavaRequirement(tc.ver)
		if gotMin != tc.wantMin {
			t.Errorf("JavaRequirement(%q) min = %d, want %d", tc.ver, gotMin, tc.wantMin)
		}
	}
}
