package translate

import "testing"

func TestNeedsZhTranslation(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{name: "empty", text: "   ", want: false},
		{name: "pure numbers", text: "12345-6789", want: false},
		{name: "pure chinese", text: "不锈钢保温杯大容量便携", want: false},
		{name: "chinese with model", text: "适用于 iPhone 16 Pro 透明防摔手机壳 500ml", want: false},
		{name: "english title", text: "Insulated Stainless Steel Water Bottle 32oz", want: true},
		{name: "english review", text: "Great quality! Keeps water cold all day long.", want: true},
		{name: "english with few chinese chars", text: "Great product 很好用，highly recommended for everyone!", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeedsZhTranslation(tc.text); got != tc.want {
				t.Fatalf("NeedsZhTranslation(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}
