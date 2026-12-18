package infrastructure

import (
	"reflect"
	"testing"
)

func TestSplitUpstreamCategoryPath(t *testing.T) {
	cases := []struct {
		name         string
		categoryPath string
		mainCategory string
		categoryZh   string
		want         []string
	}{
		{
			name:         "colon delimited path",
			categoryPath: "Home & Kitchen:Kitchen & Dining:Storage",
			want:         []string{"Home & Kitchen", "Kitchen & Dining", "Storage"},
		},
		{
			name:         "chevron and angle bracket delimiters",
			categoryPath: "Home & Kitchen > Kitchen › Storage",
			want:         []string{"Home & Kitchen", "Kitchen", "Storage"},
		},
		{
			name:         "fallback to main and zh category",
			categoryPath: "",
			mainCategory: "Home & Kitchen",
			categoryZh:   "厨房收纳",
			want:         []string{"Home & Kitchen", "厨房收纳"},
		},
		{
			name: "all empty returns nil",
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitUpstreamCategoryPath(tc.categoryPath, tc.mainCategory, tc.categoryZh)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("splitUpstreamCategoryPath() = %#v, want %#v", got, tc.want)
			}
		})
	}
}
